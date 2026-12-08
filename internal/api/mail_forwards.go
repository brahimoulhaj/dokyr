package api

import (
	"context"
	"net/http"
	"net/mail"
	"slices"
	"strings"

	mailsrv "panel/internal/mail"
	"panel/internal/store"
)

// A forward delivers mail for one address of a domain to other addresses, on the server or
// elsewhere; the catch-all takes any address nothing else does. A forward-only domain has
// no mailboxes: its mail all goes elsewhere.

const maxForwardRecipients = 10

// fullAddress cleans a bare address on a domain with a dot, like you@gmail.com; "" when
// it is not one.
func fullAddress(t string) string {
	t = strings.ToLower(strings.TrimSpace(t))
	a, err := mail.ParseAddress(t)
	if err != nil || a.Name != "" || a.Address != t || strings.ContainsAny(t, " ,;<>") ||
		!strings.Contains(t[strings.LastIndex(t, "@")+1:], ".") {
		return ""
	}
	return t
}

// forwardTargets cleans the addresses a forward delivers to, answering 422 when they will
// not do; self is the forward's own address, which it cannot deliver to.
func forwardTargets(w http.ResponseWriter, to []string, self string) ([]string, bool) {
	out := []string{}
	seen := map[string]bool{}
	for _, raw := range to {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		t := fullAddress(raw)
		if t == "" {
			invalid(w, "each address must be a full address like you@gmail.com")
			return nil, false
		}
		if t == self {
			invalid(w, "a forward cannot deliver to itself")
			return nil, false
		}
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		invalid(w, "to must hold at least one address")
		return nil, false
	}
	if len(out) > maxForwardRecipients {
		invalid(w, "a forward delivers to at most 10 addresses")
		return nil, false
	}
	return out, true
}

// domainAddresses are the addresses taken on a domain: its mailboxes with their aliases,
// and its forwards (as mailboxes without aliases).
func (s *Server) domainAddresses(ctx context.Context, domainID string) ([]store.MailAccount, error) {
	accounts, err := s.store.ListMailAccounts(ctx, domainID)
	if err != nil {
		return nil, err
	}
	forwards, err := s.store.ListMailForwards(ctx, domainID)
	if err != nil {
		return nil, err
	}
	for _, f := range forwards {
		accounts = append(accounts, store.MailAccount{ID: f.ID, LocalPart: f.LocalPart})
	}
	return accounts, nil
}

func (s *Server) handleListMailForwards(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	d, err := s.store.GetMailDomain(ctx, r.PathValue("id"))
	if s.storeError(w, "get mail domain", err, "") {
		return
	}
	list, err := s.store.ListMailForwards(ctx, d.ID)
	if err != nil {
		s.internal(w, "list forwards", err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

type mailForwardInput struct {
	LocalPart string   `json:"local_part"`
	To        []string `json:"to"`
}

func (s *Server) handleCreateMailForward(w http.ResponseWriter, r *http.Request) {
	var in mailForwardInput
	if !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	d, err := s.store.GetMailDomain(ctx, r.PathValue("id"))
	if s.storeError(w, "get mail domain", err, "") {
		return
	}
	if pendingDomain(w, d) {
		return
	}
	in.LocalPart = strings.ToLower(strings.TrimSpace(in.LocalPart))
	if !mailLocalPart.MatchString(in.LocalPart) {
		invalid(w, "local_part must be the part before the @, like contact")
		return
	}
	to, ok := forwardTargets(w, in.To, in.LocalPart+"@"+d.Name)
	if !ok {
		return
	}
	taken, err := s.domainAddresses(ctx, d.ID)
	if err != nil {
		s.internal(w, "list addresses", err)
		return
	}
	for _, a := range taken {
		if a.LocalPart == in.LocalPart || slices.Contains(a.Aliases, in.LocalPart) {
			invalid(w, "this address is already used on the domain")
			return
		}
	}
	cl := s.mailClient(w, ctx)
	if cl == nil {
		return
	}
	sid, err := cl.CreateForward(ctx, in.LocalPart, d.StalwartID, to)
	if err != nil {
		s.mailError(w, "create forward", err)
		return
	}
	f, err := s.store.CreateMailForward(ctx, d.ID, in.LocalPart, to, sid)
	if err != nil {
		_ = cl.DeleteForward(context.WithoutCancel(ctx), sid)
		s.storeError(w, "create forward", err, "this address is already used on the domain")
		return
	}
	s.audit(r, "mail.forward.create", "mail_forward", f.ID, f.Address, strings.Join(to, ", "))
	s.applyMail() // the forwards' sender script follows
	writeJSON(w, http.StatusCreated, f)
}

func (s *Server) handleUpdateMailForward(w http.ResponseWriter, r *http.Request) {
	var in mailForwardInput
	if !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	f, err := s.store.GetMailForward(ctx, r.PathValue("id"))
	if s.storeError(w, "get forward", err, "") {
		return
	}
	if in.LocalPart != "" && in.LocalPart != f.LocalPart {
		invalid(w, "the address of a forward cannot change")
		return
	}
	to, ok := forwardTargets(w, in.To, f.Address)
	if !ok {
		return
	}
	cl := s.mailClient(w, ctx)
	if cl == nil {
		return
	}
	if err := cl.SetForward(ctx, f.StalwartID, to); err != nil {
		s.mailError(w, "change forward", err)
		return
	}
	f, err = s.store.SetMailForward(ctx, f.ID, to)
	if s.storeError(w, "change forward", err, "") {
		return
	}
	s.audit(r, "mail.forward.update", "mail_forward", f.ID, f.Address, strings.Join(to, ", "))
	writeJSON(w, http.StatusOK, f)
}

func (s *Server) handleDeleteMailForward(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	f, err := s.store.GetMailForward(ctx, r.PathValue("id"))
	if s.storeError(w, "get forward", err, "") {
		return
	}
	cl := s.mailClient(w, ctx)
	if cl == nil {
		return
	}
	if err := cl.DeleteForward(ctx, f.StalwartID); err != nil && !mailsrv.IsType(err, "notFound") {
		s.mailError(w, "delete forward", err)
		return
	}
	if s.storeError(w, "delete forward", s.store.DeleteMailForward(ctx, f.ID), "") {
		return
	}
	s.audit(r, "mail.forward.delete", "mail_forward", f.ID, f.Address, "")
	s.applyMail() // the forwards' sender script follows
	w.WriteHeader(http.StatusNoContent)
}

// handleUpdateMailDomain sets whether a domain only forwards, and its catch-all.
func (s *Server) handleUpdateMailDomain(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ForwardOnly *bool   `json:"forward_only"`
		CatchAll    *string `json:"catch_all"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	d, err := s.store.GetMailDomain(ctx, r.PathValue("id"))
	if s.storeError(w, "get mail domain", err, "") {
		return
	}
	if pendingDomain(w, d) {
		return
	}
	forwardOnly, catchAll := d.ForwardOnly, d.CatchAll
	if in.ForwardOnly != nil {
		forwardOnly = *in.ForwardOnly
		if forwardOnly && d.Accounts > 0 {
			writeError(w, http.StatusConflict, "conflict", "delete the domain's mailboxes first")
			return
		}
	}
	if in.CatchAll != nil {
		catchAll = ""
		if strings.TrimSpace(*in.CatchAll) != "" {
			catchAll = fullAddress(*in.CatchAll)
			if catchAll == "" {
				invalid(w, "catch_all must be a full address like you@gmail.com, or empty")
				return
			}
			if strings.HasSuffix(catchAll, "@"+d.Name) {
				local := strings.TrimSuffix(catchAll, "@"+d.Name)
				taken, err := s.domainAddresses(ctx, d.ID)
				if err != nil {
					s.internal(w, "list addresses", err)
					return
				}
				found := false
				for _, a := range taken {
					found = found || a.LocalPart == local || slices.Contains(a.Aliases, local)
				}
				if !found {
					invalid(w, "catch_all on the domain itself must be one of its addresses")
					return
				}
			}
		}
	}
	if catchAll != d.CatchAll {
		cl := s.mailClient(w, ctx)
		if cl == nil {
			return
		}
		if err := cl.SetCatchAll(ctx, d.StalwartID, catchAll); err != nil {
			s.mailError(w, "set catch-all", err)
			return
		}
	}
	d, err = s.store.UpdateMailDomain(ctx, d.ID, forwardOnly, catchAll)
	if s.storeError(w, "change mail domain", err, "") {
		return
	}
	s.audit(r, "mail.domain.update", "mail_domain", d.ID, d.Name, "")
	s.applyMail() // the forwards' sender script follows
	writeJSON(w, http.StatusOK, d)
}
