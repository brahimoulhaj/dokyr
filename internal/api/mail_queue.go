package api

import (
	"context"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"panel/internal/mail"
)

// ---- the mail queue: messages the server has yet to deliver

type queuedRecipientJSON struct {
	Address string `json:"address"`
	// State: waiting (not tried yet), retrying (a temporary failure), failed (refused for
	// good: it bounces to the sender), delivered.
	State     string     `json:"state"`
	Error     string     `json:"error,omitempty"`
	Host      string     `json:"host,omitempty"` // the server that answered
	Retries   int        `json:"retries"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"` // given up on, and bounced, then
}

type queuedMessageJSON struct {
	ID         string                `json:"id"`
	From       string                `json:"from"`
	CreatedAt  time.Time             `json:"created_at"`
	NextRetry  *time.Time            `json:"next_retry,omitempty"`
	Size       int64                 `json:"size"`
	Recipients []queuedRecipientJSON `json:"recipients"`
}

func toQueuedJSON(m mail.QueuedMessage) queuedMessageJSON {
	out := queuedMessageJSON{ID: m.ID, From: m.ReturnPath, CreatedAt: m.CreatedAt, NextRetry: m.NextRetry, Size: m.Size, Recipients: []queuedRecipientJSON{}}
	for addr, r := range m.Recipients {
		item := queuedRecipientJSON{Address: addr, Retries: r.RetryCount, ExpiresAt: r.Expires.ExpiresAt, Host: r.Status.ResponseHostname}
		switch r.Status.Type {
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
		case r.Status.ResponseMessage != "" && r.Status.ResponseCode != nil:
			item.Error = strconv.Itoa(*r.Status.ResponseCode) + " " + r.Status.ResponseMessage
		case r.Status.ResponseMessage != "":
			item.Error = r.Status.ResponseMessage
		default:
			item.Error = r.Status.ErrorMessage
		}
		out.Recipients = append(out.Recipients, item)
	}
	sort.Slice(out.Recipients, func(i, j int) bool { return out.Recipients[i].Address < out.Recipients[j].Address })
	return out
}

// queueFilter says which queued messages the caller may see: all of them on a panel of
// one team or for a platform admin, else those sent from one of the team's domains.
func (s *Server) queueFilter(ctx context.Context) (func(mail.QueuedMessage) bool, error) {
	if !s.multiTenant || userFrom(ctx).PlatformAdmin {
		return func(mail.QueuedMessage) bool { return true }, nil
	}
	domains, err := s.store.ListMailDomains(ctx)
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

func (s *Server) handleListMailQueue(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cl := s.mailClient(w, ctx)
	if cl == nil {
		return
	}
	allowed, err := s.queueFilter(ctx)
	if err != nil {
		s.internal(w, "mail queue", err)
		return
	}
	list, err := cl.Queue(ctx)
	if err != nil {
		s.mailError(w, "mail queue", err)
		return
	}
	out := []queuedMessageJSON{}
	for _, m := range list {
		if allowed(m) {
			out = append(out, toQueuedJSON(m))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	writeJSON(w, http.StatusOK, out)
}

// queuedMessage is the queued message of the path, when the caller may act on it.
func (s *Server) queuedMessage(w http.ResponseWriter, r *http.Request) (*mail.Client, mail.QueuedMessage, bool) {
	ctx := r.Context()
	cl := s.mailClient(w, ctx)
	if cl == nil {
		return nil, mail.QueuedMessage{}, false
	}
	m, err := cl.QueuedMessageByID(ctx, r.PathValue("id"))
	if mail.IsType(err, "notFound") {
		writeError(w, http.StatusNotFound, "not_found", "this message is no longer in the queue")
		return nil, m, false
	}
	if err != nil {
		s.mailError(w, "mail queue", err)
		return nil, m, false
	}
	allowed, err := s.queueFilter(ctx)
	if err != nil {
		s.internal(w, "mail queue", err)
		return nil, m, false
	}
	if !allowed(m) {
		writeError(w, http.StatusNotFound, "not_found", "this message is no longer in the queue")
		return nil, m, false
	}
	return cl, m, true
}

func (s *Server) handleRetryMailQueue(w http.ResponseWriter, r *http.Request) {
	cl, m, ok := s.queuedMessage(w, r)
	if !ok {
		return
	}
	if err := cl.RetryQueued(r.Context(), m.ID); err != nil {
		s.mailError(w, "retry queued message", err)
		return
	}
	s.audit(r, "mail.queue.retry", "mail_queue", m.ID, m.ReturnPath, "")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeleteMailQueue(w http.ResponseWriter, r *http.Request) {
	cl, m, ok := s.queuedMessage(w, r)
	if !ok {
		return
	}
	if err := cl.DeleteQueued(r.Context(), m.ID); err != nil && !mail.IsType(err, "notFound") {
		s.mailError(w, "delete queued message", err)
		return
	}
	s.audit(r, "mail.queue.delete", "mail_queue", m.ID, m.ReturnPath, "")
	w.WriteHeader(http.StatusNoContent)
}
