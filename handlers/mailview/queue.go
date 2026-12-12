package mailview

import (
	"errors"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/web"

	"app/internal/mail"
	"app/models"
	"app/services"
)

type queuedRecipient struct {
	Address string `json:"address"`
	// State: waiting (not tried yet), retrying (a temporary failure), failed (refused for
	// good: it bounces to the sender), delivered.
	State     string     `json:"state"`
	Error     string     `json:"error,omitempty"`
	Host      string     `json:"host,omitempty"` // the server that answered
	Retries   int        `json:"retries"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"` // given up on, and bounced, then
}

type queuedMessage struct {
	ID         string            `json:"id"`
	From       string            `json:"from"`
	CreatedAt  time.Time         `json:"created_at"`
	NextRetry  *time.Time        `json:"next_retry,omitempty"`
	Size       int64             `json:"size"`
	Recipients []queuedRecipient `json:"recipients"`
}

func toQueued(m mail.QueuedMessage) queuedMessage {
	out := queuedMessage{ID: m.ID, From: m.ReturnPath, CreatedAt: m.CreatedAt, NextRetry: m.NextRetry, Size: m.Size, Recipients: []queuedRecipient{}}
	for addr, rc := range m.Recipients {
		item := queuedRecipient{Address: addr, Retries: rc.RetryCount, ExpiresAt: rc.Expires.ExpiresAt, Host: rc.Status.ResponseHostname}
		switch rc.Status.Type {
		case "Completed":
			item.State = "delivered"
		case "TemporaryFailure":
			item.State = "retrying"
		case "PermanentFailure":
			item.State = "failed"
		default:
			item.State = "waiting"
		}
		switch {
		case rc.Status.ResponseMessage != "" && rc.Status.ResponseCode != nil:
			item.Error = strconv.Itoa(*rc.Status.ResponseCode) + " " + rc.Status.ResponseMessage
		case rc.Status.ResponseMessage != "":
			item.Error = rc.Status.ResponseMessage
		default:
			item.Error = rc.Status.ErrorMessage
		}
		out.Recipients = append(out.Recipients, item)
	}
	sort.Slice(out.Recipients, func(i, j int) bool { return out.Recipients[i].Address < out.Recipients[j].Address })
	return out
}

// queueFilter says which queued messages the caller may see: all of them on a panel of
// one team or for a platform admin, else those sent from one of the team's domains.
func queueFilter(r *web.Request) (func(mail.QueuedMessage) bool, error) {
	user := models.CurrentUser(r)
	if !services.From(r).MultiTenant || (user != nil && user.PlatformAdmin) {
		return func(mail.QueuedMessage) bool { return true }, nil
	}
	domains, err := services.Store(r).ListMailDomains(r)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(domains))
	for i, d := range domains {
		names[i] = d.Name
	}
	return func(m mail.QueuedMessage) bool {
		_, domain, ok := strings.Cut(m.ReturnPath, "@")
		return ok && slices.Contains(names, strings.ToLower(domain))
	}, nil
}

// mailClient is the admin client of a ready mail server; the message says why not.
func queueClient(r *web.Request) (*mail.Client, string) {
	svc := services.From(r)
	if svc.Mail == nil {
		return nil, "the mail server is not available"
	}
	cl, err := svc.Mail.Client(r)
	if errors.Is(err, mail.ErrNotReady) {
		return nil, "the mail server is not installed or not ready yet"
	}
	if err != nil {
		return nil, "the mail server does not answer"
	}
	return cl, ""
}

func serverMessage(err error) string {
	var e *mail.Error
	if errors.As(err, &e) {
		return err.Error()
	}
	return "the mail server does not answer"
}

// queueProps lists the messages waiting to go out, newest first, for the Queue tab; the
// second value is what went wrong, if anything.
func queueProps(r *web.Request) ([]queuedMessage, string) {
	out := []queuedMessage{}
	cl, msg := queueClient(r)
	if cl == nil {
		return out, msg
	}
	allowed, err := queueFilter(r)
	if err != nil {
		return out, "could not read the mail queue"
	}
	list, err := cl.Queue(r)
	if err != nil {
		return out, serverMessage(err)
	}
	for _, m := range list {
		if allowed(m) {
			out = append(out, toQueued(m))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, ""
}

// queued is the queued message of the path, when the caller may act on it.
func queued(r *web.Request) (*mail.Client, mail.QueuedMessage, *web.Response) {
	back := web.Redirect("/mail?tab=queue")
	cl, msg := queueClient(r)
	if cl == nil {
		return nil, mail.QueuedMessage{}, back.With("status", "mail-error: "+msg)
	}
	gone := back.With("status", "mail-error: this message is no longer in the queue")
	m, err := cl.QueuedMessageByID(r, r.PathValue("id"))
	if mail.IsType(err, "notFound") {
		return nil, m, gone
	}
	if err != nil {
		return nil, m, back.With("status", "mail-error: "+serverMessage(err))
	}
	allowed, err := queueFilter(r)
	if err != nil {
		return nil, m, back.With("status", "mail-error: could not read the mail queue")
	}
	if !allowed(m) {
		return nil, m, gone
	}
	return cl, m, nil
}

// RetryQueued tries to deliver a queued message now.
func RetryQueued(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}
	cl, m, fail := queued(r)
	if fail != nil {
		return fail
	}
	back := web.Redirect("/mail?tab=queue")
	if err := cl.RetryQueued(r, m.ID); err != nil {
		return back.With("status", "mail-error: "+serverMessage(err))
	}
	record(r, "mail.queue.retry", m.ReturnPath, m.ID)
	return back
}

// DestroyQueued drops a queued message: it is not delivered and no bounce is sent.
func DestroyQueued(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}
	cl, m, fail := queued(r)
	if fail != nil {
		return fail
	}
	back := web.Redirect("/mail?tab=queue")
	if err := cl.DeleteQueued(r, m.ID); err != nil && !mail.IsType(err, "notFound") {
		return back.With("status", "mail-error: "+serverMessage(err))
	}
	record(r, "mail.queue.delete", m.ReturnPath, m.ID)
	return back
}
