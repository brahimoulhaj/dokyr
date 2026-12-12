package mailview

import (
	"context"
	"errors"
	"net/http"
	netmail "net/mail"
	"regexp"
	"slices"
	"strings"

	"go.laravel.com/web"

	"app/internal/mail"
	"app/internal/store"
	"app/services"
)

const maxForwardRecipients = 10

var mailLocalPart = regexp.MustCompile(`^[a-z0-9]([a-z0-9._+-]{0,62}[a-z0-9])?$`)

type ForwardInput struct {
	LocalPart string   `json:"local_part"`
	To        []string `json:"to"`
}

func IndexForwards(r *web.Request) *web.Response {
	d, fail := loadDomain(r)
	if fail != nil {
		return fail
	}
	list, err := services.Store(r).ListMailForwards(r, d.ID)
	if err != nil {
		return web.Fail(err)
	}
	return noStore(web.JSON(list))
}

func StoreForward(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}
	in, err := r.Bind[ForwardInput]()
	if err != nil {
		return web.Fail(err)
	}
	d, fail := loadDomain(r)
	if fail != nil {
		return fail
	}
	if fail := pendingDomain(d); fail != nil {
		return fail
	}

	in.LocalPart = strings.ToLower(strings.TrimSpace(in.LocalPart))
	if !mailLocalPart.MatchString(in.LocalPart) {
		return web.Invalid("local_part", "local_part must be the part before the @, like contact")
	}
	to, fail := forwardTargets(in.To, in.LocalPart+"@"+d.Name)
	if fail != nil {
		return fail
	}
	taken, err := domainAddresses(r, d.ID)
	if err != nil {
		return web.Fail(err)
	}
	if slices.ContainsFunc(taken, func(a store.MailAccount) bool {
		return a.LocalPart == in.LocalPart || slices.Contains(a.Aliases, in.LocalPart)
	}) {
		return web.Invalid("local_part", "this address is already used on the domain")
	}

	cl, fail := readyMailClient(r)
	if fail != nil {
		return fail
	}
	sid, err := cl.CreateForward(r, in.LocalPart, d.StalwartID, to)
	if err != nil {
		return mailFailure(err)
	}
	f, err := services.Store(r).CreateMailForward(r, d.ID, in.LocalPart, to, sid)
	if errors.Is(err, store.ErrConflict) {
		_ = cl.DeleteForward(context.WithoutCancel(r), sid)
		return web.Invalid("local_part", "this address is already used on the domain")
	} else if err != nil {
		_ = cl.DeleteForward(context.WithoutCancel(r), sid)
		return web.Fail(err)
	}

	applyMail(r)
	dispatchMailChanged(r)
	return web.Created(f)
}

func UpdateForward(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}
	in, err := r.Bind[ForwardInput]()
	if err != nil {
		return web.Fail(err)
	}
	f, fail := loadForward(r)
	if fail != nil {
		return fail
	}
	if in.LocalPart != "" && in.LocalPart != f.LocalPart {
		return web.Invalid("local_part", "the address of a forward cannot change")
	}
	to, fail := forwardTargets(in.To, f.Address)
	if fail != nil {
		return fail
	}

	cl, fail := readyMailClient(r)
	if fail != nil {
		return fail
	}
	if err := cl.SetForward(r, f.StalwartID, to); err != nil {
		return mailFailure(err)
	}
	f, err = services.Store(r).SetMailForward(r, f.ID, to)
	if err != nil {
		return notFound(err)
	}

	dispatchMailChanged(r)
	return web.JSON(f)
}

func DestroyForward(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}
	f, fail := loadForward(r)
	if fail != nil {
		return fail
	}
	cl, fail := readyMailClient(r)
	if fail != nil {
		return fail
	}
	if err := cl.DeleteForward(r, f.StalwartID); err != nil && !mail.IsType(err, "notFound") {
		return mailFailure(err)
	}
	if err := services.Store(r).DeleteMailForward(r, f.ID); err != nil {
		return notFound(err)
	}

	applyMail(r)
	dispatchMailChanged(r)
	return web.NoContent()
}

func loadForward(r *web.Request) (store.MailForward, *web.Response) {
	st := services.Store(r)
	id := r.PathValue("id")
	if err := st.InOrg(r, store.KindMailForward, id); err != nil {
		return store.MailForward{}, notFound(err)
	}
	f, err := st.GetMailForward(r, id)
	if err != nil {
		return store.MailForward{}, notFound(err)
	}
	return f, nil
}

// fullAddress cleans a bare address on a domain with a dot, like you@gmail.com; "" when
// it is not one.
func fullAddress(t string) string {
	t = strings.ToLower(strings.TrimSpace(t))
	a, err := netmail.ParseAddress(t)
	if err != nil || a.Name != "" || a.Address != t || strings.ContainsAny(t, " ,;<>") ||
		!strings.Contains(t[strings.LastIndex(t, "@")+1:], ".") {
		return ""
	}
	return t
}

// forwardTargets cleans the addresses a forward delivers to; self is the forward's own
// address, which it cannot deliver to.
func forwardTargets(to []string, self string) ([]string, *web.Response) {
	out := []string{}
	for _, raw := range to {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		t := fullAddress(raw)
		switch {
		case t == "":
			return nil, web.Invalid("to", "each address must be a full address like you@gmail.com")
		case t == self:
			return nil, web.Invalid("to", "a forward cannot deliver to itself")
		case !slices.Contains(out, t):
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return nil, web.Invalid("to", "to must hold at least one address")
	}
	if len(out) > maxForwardRecipients {
		return nil, web.Invalid("to", "a forward delivers to at most 10 addresses")
	}
	return out, nil
}

// domainAddresses are the addresses taken on a domain: its mailboxes with their aliases,
// and its forwards (as mailboxes without aliases).
func domainAddresses(r *web.Request, domainID string) ([]store.MailAccount, error) {
	st := services.Store(r)
	accounts, err := st.ListMailAccounts(r, domainID)
	if err != nil {
		return nil, err
	}
	forwards, err := st.ListMailForwards(r, domainID)
	if err != nil {
		return nil, err
	}
	for _, f := range forwards {
		accounts = append(accounts, store.MailAccount{ID: f.ID, LocalPart: f.LocalPart})
	}
	return accounts, nil
}
