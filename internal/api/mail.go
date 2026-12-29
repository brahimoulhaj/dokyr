package api

import (
	"context"
	"crypto/rand"
	"errors"
	"math/big"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"panel/internal/i18n"
	"panel/internal/mail"
	"panel/internal/proxy"
	"panel/internal/store"
)

// MailServer runs the panel's mail server (internal/mail).
type MailServer interface {
	Apply(ctx context.Context) error
	State(ctx context.Context) string
	Client(ctx context.Context) (*mail.Client, error)
	Host() string
	SetRelay(ctx context.Context, r store.MailRelay) error
	RunChange(context.Context, mail.Change, func(context.Context) bool) error
	Operation() (mail.Operation, bool)
	OperationLog(id string) []mail.LogLine
}

func (s *Server) SetMail(m MailServer) { s.mail = m }

type mailServerJSON struct {
	Enabled           bool       `json:"enabled"`
	Status            string     `json:"status"` // "", installing, ready, failed
	State             string     `json:"state"`  // the container's
	Hostname          string     `json:"hostname"`
	SuggestedHostname string     `json:"suggested_hostname,omitempty"`
	LastError         string     `json:"last_error,omitempty"`
	Cause             *causeJSON `json:"cause,omitempty"` // what the last error means, when it is a known one
	Ports             []int      `json:"ports"`
	InternalHost      string     `json:"internal_host"` // what apps on the server send to
	Webmail           bool       `json:"webmail"`
	WebmailURL        string     `json:"webmail_url,omitempty"`
	WebmailState      string     `json:"webmail_state,omitempty"` // the container's
	Relay             *relayJSON `json:"relay,omitempty"`
	HourlyLimit       int        `json:"hourly_limit"` // messages each domain may send an hour; 0 = no cap
}

type relayJSON struct {
	Host        string `json:"host"`
	Port        int    `json:"port"`
	TLS         bool   `json:"tls"`
	Username    string `json:"username,omitempty"`
	HasPassword bool   `json:"has_password"`
}

func (s *Server) requireMail(w http.ResponseWriter) bool {
	if s.mail == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "the mail server is not available")
		return false
	}
	return true
}

// mailClient is the admin client of a ready mail server; it answers 409 otherwise.
func (s *Server) mailClient(w http.ResponseWriter, ctx context.Context) *mail.Client {
	if !s.requireMail(w) {
		return nil
	}
	cl, err := s.mail.Client(ctx)
	if errors.Is(err, mail.ErrNotReady) {
		writeError(w, http.StatusConflict, "mail_off", "the mail server is not installed or not ready yet")
		return nil
	}
	if err != nil {
		s.internal(w, "mail server", err)
		return nil
	}
	return cl
}

// mailError answers an error of the mail server.
func (s *Server) mailError(w http.ResponseWriter, what string, err error) {
	var e *mail.Error
	switch {
	case errors.As(err, &e):
		s.log.Warn(what, "error", err)
		writeError(w, http.StatusBadGateway, "mail_server", err.Error())
	case errors.Is(err, mail.ErrUnauthorized):
		s.internal(w, what, err)
	default:
		s.log.Warn(what, "error", err)
		writeError(w, http.StatusBadGateway, "mail_server", "the mail server does not answer")
	}
}

func (s *Server) handleGetMailServer(w http.ResponseWriter, r *http.Request) {
	if !s.requireMail(w) {
		return
	}
	ctx := r.Context()
	cfg, err := s.store.GetMailServer(ctx)
	if err != nil {
		s.internal(w, "mail server settings", err)
		return
	}
	s.writeMailServer(w, ctx, cfg)
}

func (s *Server) writeMailServer(w http.ResponseWriter, ctx context.Context, cfg store.MailServerSettings) {
	lang := i18n.Default
	if l, ok := w.(interface{ Language() string }); ok {
		lang = l.Language()
	}
	out := mailServerJSON{Enabled: cfg.Enabled, Status: cfg.Status, State: s.mail.State(ctx), Hostname: cfg.Hostname,
		LastError: cfg.LastError, Cause: causeOf(lang, cfg.LastError), Ports: mail.Ports, InternalHost: s.mail.Host()}
	if cfg.Hostname != "" {
		// The container answers to its hostname on the shared network too, and its certificate matches it.
		out.InternalHost = cfg.Hostname
	}
	if cfg.Enabled && cfg.Webmail {
		out.Webmail = true
		out.WebmailURL = "https://" + cfg.Hostname + mail.WebmailPath + "/"
		if ws, ok := s.mail.(interface {
			WebmailState(context.Context) string
		}); ok {
			out.WebmailState = ws.WebmailState(ctx)
		}
	}
	out.HourlyLimit = cfg.HourlyLimit
	if r := cfg.Relay; r.Host != "" {
		out.Relay = &relayJSON{Host: r.Host, Port: r.Port, TLS: r.TLS, Username: r.Username, HasPassword: r.Password != ""}
	}
	if !cfg.Enabled {
		out.Status = ""
	}
	if cfg.Hostname == "" {
		if domain, _, err := s.store.GetSetting(ctx, store.SettingPanelDomain); err == nil && domain != "" {
			out.SuggestedHostname = "mail." + domain
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// mailHost returns the hostname the mail server owns, "" without one. It stays reserved
// while the server is turned off: it cannot change after the install.
func (s *Server) mailHost(ctx context.Context) (string, error) {
	ms, err := s.store.GetMailServer(ctx)
	if err != nil || (!ms.Enabled && ms.AdminUser == "") {
		return "", err
	}
	return ms.Hostname, nil
}

// handlePutMailServer installs the mail server (or turns it off). The hostname is fixed
// by the first setup: it is the MX of every domain.
func (s *Server) handlePutMailServer(w http.ResponseWriter, r *http.Request) {
	if !s.requireMail(w) {
		return
	}
	var in struct {
		Enabled  bool   `json:"enabled"`
		Hostname string `json:"hostname"`
		Webmail  *bool  `json:"webmail"` // left out: unchanged
		// HourlyLimit caps each domain's outgoing messages an hour; left out: unchanged.
		HourlyLimit *int `json:"hourly_limit"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !s.mailChange.TryLock() {
		writeError(w, http.StatusConflict, "busy", "a mail server operation is already in progress")
		return
	}
	defer s.mailChange.Unlock()
	ctx := r.Context()
	cfg, err := s.store.GetMailServer(ctx)
	if err != nil {
		s.internal(w, "mail server settings", err)
		return
	}
	if !in.Enabled {
		s.runMail(mail.Change{Action: mail.ActionDisable})
		s.audit(r, "mail.server.disable", "mail_server", "", cfg.Hostname, "")
		cfg.Enabled = false
		s.writeMailServer(w, ctx, cfg)
		return
	}
	in.Hostname = strings.ToLower(strings.TrimSpace(in.Hostname))
	// Keep omission in the queue. The current hostname is only for validation and the response.
	change := mail.Change{Hostname: in.Hostname, Webmail: in.Webmail, HourlyLimit: in.HourlyLimit}
	if in.Hostname == "" {
		in.Hostname = cfg.Hostname
	}
	if cfg.AdminUser != "" && in.Hostname != cfg.Hostname {
		writeError(w, http.StatusConflict, "conflict", "the mail server's hostname cannot change after it is installed")
		return
	}
	if err := proxy.ValidHost(in.Hostname); err != nil || strings.HasPrefix(in.Hostname, "*") {
		invalid(w, "hostname must be a hostname of its own like mail.example.com")
		return
	}
	if cfg.AdminUser == "" {
		panelDomain, _, err := s.store.GetSetting(ctx, store.SettingPanelDomain)
		if err != nil {
			s.internal(w, "mail server settings", err)
			return
		}
		taken, err := s.store.HostRouted(ctx, in.Hostname)
		if err != nil {
			s.internal(w, "mail server settings", err)
			return
		}
		obs, err := s.store.GetObjectStoreSettings(ctx)
		if err != nil {
			s.internal(w, "mail server settings", err)
			return
		}
		if taken || in.Hostname == panelDomain || in.Hostname == s.registryDomain(ctx) || in.Hostname == obs.Domain {
			writeError(w, http.StatusConflict, "conflict", "this hostname is already used by the panel or an app")
			return
		}
	}
	if in.HourlyLimit != nil && (*in.HourlyLimit < 0 || *in.HourlyLimit > 1000000) {
		invalid(w, "hourly_limit must be between 0 (no limit) and 1000000")
		return
	}
	if !cfg.Enabled || cfg.Status == store.MailInstalling {
		change.Action = mail.ActionEnable
		if cfg.AdminUser == "" || cfg.Status == store.MailInstalling {
			change.Action = mail.ActionInstall
			cfg.Status = store.MailInstalling
		}
		s.audit(r, "mail.server.install", "mail_server", "", in.Hostname, "")
	}
	if in.HourlyLimit != nil && *in.HourlyLimit != cfg.HourlyLimit {
		cfg.HourlyLimit = *in.HourlyLimit
		s.audit(r, "mail.limit.set", "mail_server", "", in.Hostname, strconv.Itoa(*in.HourlyLimit))
	}
	if in.Webmail != nil && *in.Webmail != cfg.Webmail {
		cfg.Webmail = *in.Webmail
		s.audit(r, map[bool]string{true: "mail.webmail.enable", false: "mail.webmail.disable"}[*in.Webmail], "mail_server", "", in.Hostname, "")
	}
	s.runMail(change)
	// Return the requested settings while the worker converges.
	cfg.Enabled, cfg.Hostname, cfg.LastError = true, in.Hostname, ""
	s.writeMailServer(w, ctx, cfg)
}

// handlePutMailRelay sends outside mail through another provider's SMTP server (Amazon
// SES, Brevo, Mailgun…), for a server whose own address mail providers do not trust.
// A password left out keeps the saved one.
func (s *Server) handlePutMailRelay(w http.ResponseWriter, r *http.Request) {
	if !s.requireMail(w) {
		return
	}
	var in struct {
		Host     string `json:"host"`
		Port     int    `json:"port"`
		TLS      bool   `json:"tls"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	in.Host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(in.Host)), ".")
	in.Username = strings.TrimSpace(in.Username)
	if err := proxy.ValidHost(in.Host); err != nil || strings.HasPrefix(in.Host, "*") || !strings.Contains(in.Host, ".") {
		invalid(w, "host must be the relay's SMTP server, like smtp-relay.brevo.com")
		return
	}
	if in.Port == 0 {
		in.Port = 587
	}
	if in.Port < 1 || in.Port > 65535 {
		invalid(w, "port must be between 1 and 65535")
		return
	}
	if len(in.Username) > 256 || len(in.Password) > 512 || strings.ContainsAny(in.Username+in.Password, "\r\n") {
		invalid(w, "the username or password is too long or has a line break")
		return
	}
	cfg, err := s.store.GetMailServer(ctx)
	if err != nil {
		s.internal(w, "mail server settings", err)
		return
	}
	if !cfg.Enabled {
		writeError(w, http.StatusConflict, "mail_off", "the mail server is not installed or not ready yet")
		return
	}
	if in.Username != "" && in.Password == "" && (cfg.Relay.Password == "" || cfg.Relay.Username != in.Username) {
		invalid(w, "give the relay's password")
		return
	}
	if err := s.mail.SetRelay(ctx, store.MailRelay{Host: in.Host, Port: in.Port, TLS: in.TLS, Username: in.Username, Password: in.Password}); err != nil {
		s.internal(w, "mail relay", err)
		return
	}
	s.audit(r, "mail.relay.set", "mail_server", "", in.Host, "")
	s.applyMail()
	s.handleGetMailServer(w, r)
}

// handleDeleteMailRelay sends outside mail straight to each recipient's MX again.
func (s *Server) handleDeleteMailRelay(w http.ResponseWriter, r *http.Request) {
	if !s.requireMail(w) {
		return
	}
	ctx := r.Context()
	if err := s.mail.SetRelay(ctx, store.MailRelay{}); err != nil {
		s.internal(w, "mail relay", err)
		return
	}
	s.audit(r, "mail.relay.remove", "mail_server", "", "", "")
	s.applyMail()
	s.handleGetMailServer(w, r)
}

// applyMail sets the mail server up in the background: pulling and the first setup take
// a minute; the status says how it goes.
func (s *Server) applyMail() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		if err := s.mail.Apply(ctx); err != nil {
			s.log.Warn("mail server", "error", err)
		}
	}()
}

// runMail appends under mailChange. Only workers wait for earlier changes.
func (s *Server) runMail(change mail.Change) {
	previous, done := s.mailTail, make(chan struct{})
	s.mailTail = done
	go func() {
		defer close(done)
		if previous != nil {
			<-previous
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		if err := s.mail.RunChange(ctx, change, s.applyProxy); err != nil {
			s.log.Warn("mail server", "action", change.Action, "error", err)
		}
	}()
}

// handleGetMailOperation answers the last install or turn-off of the mail server, or null.
func (s *Server) handleGetMailOperation(w http.ResponseWriter, r *http.Request) {
	if !s.requireMail(w) {
		return
	}
	op, ok := s.mail.Operation()
	if !ok {
		writeJSON(w, http.StatusOK, nil)
		return
	}
	writeJSON(w, http.StatusOK, op)
}

// handleGetMailOperationLog answers the last operation's log.
func (s *Server) handleGetMailOperationLog(w http.ResponseWriter, r *http.Request) {
	if !s.requireMail(w) {
		return
	}
	lines := s.mail.OperationLog(r.URL.Query().Get("id"))
	if lines == nil {
		writeError(w, http.StatusNotFound, "not_found", "this operation log is no longer available")
		return
	}
	writeJSON(w, http.StatusOK, lines)
}

// ---- domains

var mailLocalPart = regexp.MustCompile(`^[a-z0-9]([a-z0-9._+-]{0,62}[a-z0-9])?$`)

type mailRecordJSON struct {
	mail.Record
	Status string   `json:"status,omitempty"` // ok, missing, different; empty when not checked
	Found  []string `json:"found,omitempty"`  // what DNS answers, when it differs
}

type mailDomainJSON struct {
	store.MailDomain
	Records []mailRecordJSON `json:"records,omitempty"`
}

func (s *Server) handleListMailDomains(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListMailDomains(r.Context())
	if err != nil {
		s.internal(w, "list mail domains", err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateMailDomain(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name        string `json:"name"`
		ForwardOnly bool   `json:"forward_only"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	name := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(in.Name)), ".")
	if err := proxy.ValidHost(name); err != nil || strings.HasPrefix(name, "*") || !strings.Contains(name, ".") {
		invalid(w, "name must be a domain like example.com")
		return
	}
	cl := s.mailClient(w, ctx)
	if cl == nil {
		return
	}
	cfg, err := s.store.GetMailServer(ctx)
	if err != nil {
		s.internal(w, "mail server settings", err)
		return
	}
	if name == cfg.Hostname {
		writeError(w, http.StatusConflict, "conflict", "this is the mail server's own hostname")
		return
	}
	// A name another team added and never proved is freed after a while.
	if _, err := s.store.ForgetStaleMailDomain(ctx, name, time.Now().Add(-mailProofWindow)); err != nil {
		s.internal(w, "mail domain", err)
		return
	}
	if _, err := s.store.MailDomainByName(ctx, name); err == nil {
		writeError(w, http.StatusConflict, "conflict", "this domain is already added")
		return
	} else if !errors.Is(err, store.ErrNotFound) {
		s.internal(w, "mail domain", err)
		return
	}
	// On a panel shared by teams, a team proves it owns the domain before the mail
	// server takes it: until then mail sent from this server to the domain would be
	// delivered to that team. The server's own people are trusted.
	if s.needsDomainProof(ctx) {
		d, err := s.store.CreateMailDomain(ctx, name, "", in.ForwardOnly)
		if s.storeError(w, "create mail domain", err, "this domain is already added") {
			return
		}
		s.audit(r, "mail.domain.add", "mail_domain", d.ID, d.Name, "pending")
		writeJSON(w, http.StatusCreated, d)
		return
	}
	sid, made, err := s.serverDomain(ctx, cl, name)
	if err != nil {
		s.mailError(w, "create mail domain", err)
		return
	}
	d, err := s.store.CreateMailDomain(ctx, name, sid, in.ForwardOnly)
	if err != nil {
		if made {
			_ = cl.DeleteDomain(context.WithoutCancel(ctx), sid)
		}
		s.storeError(w, "create mail domain", err, "this domain is already added")
		return
	}
	s.audit(r, "mail.domain.add", "mail_domain", d.ID, d.Name, "")
	warning := s.autoPublishMail(r, d)
	s.applyMail() // the forwards' sender script follows
	writeJSON(w, http.StatusCreated, struct {
		store.MailDomain
		Warning string `json:"dns_warning,omitempty"`
	}{d, warning})
}

// mailProofWindow is how long a team has to prove a domain before another may add it.
const mailProofWindow = 7 * 24 * time.Hour

// needsDomainProof: on a panel shared by teams, a domain added by someone other than a
// platform admin waits for both routing and claim-specific DNS proof.
func (s *Server) needsDomainProof(ctx context.Context) bool {
	return s.multiTenant && !userFrom(ctx).PlatformAdmin
}

// pendingDomain refuses what needs the domain on the mail server while it is not proven.
func pendingDomain(w http.ResponseWriter, d store.MailDomain) bool {
	if d.Pending {
		writeError(w, http.StatusConflict, "conflict", "verify this domain first with its MX and TXT records")
		return true
	}
	return false
}

// The MX routes mail, but can outlive a previous claim. The TXT value
// binds control of DNS to this pending domain's unique ID.
func proofRecords(d store.MailDomain, host string) []mail.Record {
	return []mail.Record{
		{Name: d.Name, Type: "MX", Value: host, Priority: 10, Purpose: "mx", Required: true},
		{Name: d.Name, Type: "TXT", Value: "dokyr-mail-verification=" + d.ID, Purpose: "verification", Required: true},
	}
}

// serverDomain puts the domain on the mail server. A domain left there by an earlier
// attempt is taken over: the panel's records say who owns a domain, and nobody does.
func (s *Server) serverDomain(ctx context.Context, cl *mail.Client, name string) (sid string, made bool, err error) {
	sid, err = cl.FindDomain(ctx, name)
	if err == nil && sid == "" {
		sid, err = cl.CreateDomain(ctx, name)
		made = err == nil
	}
	return sid, made, err
}

// handleVerifyMailDomain proves a pending domain: when both DNS records match, the domain goes on the server and its other records follow.
func (s *Server) handleVerifyMailDomain(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	d, err := s.store.GetMailDomain(ctx, r.PathValue("id"))
	if s.storeError(w, "get mail domain", err, "") {
		return
	}
	if !d.Pending {
		writeJSON(w, http.StatusOK, d)
		return
	}
	cfg, err := s.store.GetMailServer(ctx)
	if err != nil {
		s.internal(w, "mail server settings", err)
		return
	}
	cl := s.mailClient(w, ctx)
	if cl == nil {
		return
	}
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for _, rec := range proofRecords(d, cfg.Hostname) {
		if status, _ := s.mailDNS(cctx, rec); status != "ok" {
			writeError(w, http.StatusUnprocessableEntity, "not_verified", "the required MX and verification TXT records were not found")
			return
		}
	}
	sid, made, err := s.serverDomain(ctx, cl, d.Name)
	if err != nil {
		s.mailError(w, "verify mail domain", err)
		return
	}
	d, err = s.store.VerifyMailDomain(ctx, d.ID, sid)
	if err != nil {
		if made {
			_ = cl.DeleteDomain(context.WithoutCancel(ctx), sid)
		}
		s.storeError(w, "verify mail domain", err, "")
		return
	}
	s.audit(r, "mail.domain.verify", "mail_domain", d.ID, d.Name, "")
	s.applyMail() // the forwards' sender script follows
	writeJSON(w, http.StatusOK, d)
}

// handleGetMailDomain answers a domain with the DNS records it needs; with ?check=1 each
// is looked up.
func (s *Server) handleGetMailDomain(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	d, err := s.store.GetMailDomain(ctx, r.PathValue("id"))
	if s.storeError(w, "get mail domain", err, "") {
		return
	}
	cl := s.mailClient(w, ctx)
	if cl == nil {
		return
	}
	check := r.URL.Query().Get("check") == "1"
	if d.Pending {
		cfg, err := s.store.GetMailServer(ctx)
		if err != nil {
			s.internal(w, "mail server settings", err)
			return
		}
		out := mailDomainJSON{MailDomain: d}
		for _, rec := range proofRecords(d, cfg.Hostname) {
			item := mailRecordJSON{Record: rec}
			if check {
				cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
				item.Status, item.Found = s.mailDNS(cctx, rec)
				cancel()
			}
			out.Records = append(out.Records, item)
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	sd, err := cl.Domain(ctx, d.StalwartID)
	if err != nil {
		s.mailError(w, "get mail domain", err)
		return
	}
	out := mailDomainJSON{MailDomain: d, Records: []mailRecordJSON{}}
	for _, rec := range mail.ParseZone(sd.ZoneFile) {
		if !mail.Served(rec) {
			continue
		}
		item := mailRecordJSON{Record: rec}
		if check {
			cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			item.Status, item.Found = s.mailDNS(cctx, rec)
			cancel()
		}
		out.Records = append(out.Records, item)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleDeleteMailDomain(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	d, err := s.store.GetMailDomain(ctx, r.PathValue("id"))
	if s.storeError(w, "get mail domain", err, "") {
		return
	}
	if d.Accounts > 0 {
		writeError(w, http.StatusConflict, "conflict", "delete the domain's mailboxes first")
		return
	}
	cl := s.mailClient(w, ctx)
	if cl == nil {
		return
	}
	// Its forwards go with it.
	forwards, err := s.store.ListMailForwards(ctx, d.ID)
	if err != nil {
		s.internal(w, "list forwards", err)
		return
	}
	for _, f := range forwards {
		if err := cl.DeleteForward(ctx, f.StalwartID); err != nil && !mail.IsType(err, "notFound") {
			s.mailError(w, "delete forward", err)
			return
		}
		if err := s.store.DeleteMailForward(ctx, f.ID); err != nil {
			s.internal(w, "delete forward", err)
			return
		}
	}
	s.mailDNSWrite.Lock()
	defer s.mailDNSWrite.Unlock()
	if !d.Pending { // a pending domain was never on the mail server
		if err := cl.DeleteDomain(ctx, d.StalwartID); err != nil && !mail.IsType(err, "notFound") {
			s.mailError(w, "delete mail domain", err)
			return
		}
	}
	if s.storeError(w, "delete mail domain", s.store.DeleteMailDomain(ctx, d.ID), "delete the domain's mailboxes first") {
		return
	}
	s.audit(r, "mail.domain.delete", "mail_domain", d.ID, d.Name, "")
	s.applyMail() // the forwards' sender script follows
	w.WriteHeader(http.StatusNoContent)
}

// lookupMailRecord checks one record against DNS: ok, missing, or different with what
// DNS answers instead.
func lookupMailRecord(ctx context.Context, res *net.Resolver, rec mail.Record) (string, []string) {
	var found []string
	var err error
	match := false
	same := func(a, b string) bool {
		return strings.EqualFold(strings.TrimSuffix(a, "."), strings.TrimSuffix(b, "."))
	}
	switch rec.Type {
	case "MX":
		var mxs []*net.MX
		mxs, err = res.LookupMX(ctx, rec.Name)
		for _, mx := range mxs {
			found = append(found, strings.TrimSuffix(mx.Host, "."))
			match = match || same(mx.Host, rec.Value)
		}
	case "TXT":
		var txts []string
		txts, err = res.LookupTXT(ctx, rec.Name)
		squash := strings.NewReplacer(" ", "", "\t", "")
		for _, t := range txts {
			if rec.Purpose == "verification" {
				if t == rec.Value {
					match = true
					found = append(found, t)
				}
				continue
			}
			// Only the records of the same kind: a name has other TXT records too.
			if kind, _, _ := strings.Cut(rec.Value, ";"); !strings.HasPrefix(t, strings.Fields(kind)[0]) {
				continue
			}
			found = append(found, t)
			match = match || squash.Replace(t) == squash.Replace(rec.Value) || (rec.Purpose == "spf" && mail.SPFCovers(t, rec.Value))
		}
	case "CNAME":
		var cname string
		cname, err = res.LookupCNAME(ctx, rec.Name)
		if err == nil && !same(cname, rec.Name) {
			found = append(found, strings.TrimSuffix(cname, "."))
			match = same(cname, rec.Value)
		}
	case "SRV":
		var srvs []*net.SRV
		_, srvs, err = res.LookupSRV(ctx, "", "", rec.Name)
		f := strings.Fields(rec.Value) // priority weight port target
		for _, srv := range srvs {
			found = append(found, strings.TrimSuffix(srv.Target, ".")+":"+strconv.Itoa(int(srv.Port)))
			match = match || (len(f) == 4 && same(srv.Target, f[3]) && strconv.Itoa(int(srv.Port)) == f[2])
		}
	default:
		return "", nil
	}
	switch {
	case match:
		return "ok", nil
	case len(found) == 0 || err != nil:
		return "missing", nil
	default:
		return "different", found
	}
}

// ---- mailboxes

type mailAccountJSON struct {
	store.MailAccount
	UsedMB   *int64 `json:"used_mb,omitempty"`
	Password string `json:"password,omitempty"` // a password the panel made, shown once
}

func (s *Server) handleListMailAccounts(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	d, err := s.store.GetMailDomain(ctx, r.PathValue("id"))
	if s.storeError(w, "get mail domain", err, "") {
		return
	}
	list, err := s.store.ListMailAccounts(ctx, d.ID)
	if err != nil {
		s.internal(w, "list mailboxes", err)
		return
	}
	out := make([]mailAccountJSON, len(list))
	ids := []string{}
	for i, a := range list {
		out[i] = mailAccountJSON{MailAccount: a}
		ids = append(ids, a.StalwartID)
	}
	// Disk use is the server's: shown when it answers.
	if s.mail != nil {
		if cl, err := s.mail.Client(ctx); err == nil {
			if use, err := cl.Usage(ctx, ids); err == nil {
				for i := range out {
					if b, ok := use[out[i].StalwartID]; ok {
						mb := b >> 20
						out[i].UsedMB = &mb
					}
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

type mailAccountInput struct {
	LocalPart   string   `json:"local_part"`
	DisplayName string   `json:"display_name"`
	Password    string   `json:"password"`
	QuotaMB     int      `json:"quota_mb"`
	Aliases     []string `json:"aliases"`
}

// maxMailQuotaMB is 1 TiB.
const maxMailQuotaMB = 1 << 20

// mailAccountProblem checks a mailbox's fields; others are the domain's other mailboxes,
// whose addresses and aliases it cannot take.
func mailAccountProblem(in *mailAccountInput, others []store.MailAccount) string {
	in.DisplayName = strings.TrimSpace(in.DisplayName)
	if len(in.DisplayName) > 100 {
		return "display_name must be at most 100 characters"
	}
	if in.QuotaMB < 0 || in.QuotaMB > maxMailQuotaMB {
		return "quota_mb must be between 0 (no limit) and 1048576"
	}
	if len(in.Aliases) > 20 {
		return "a mailbox has at most 20 aliases"
	}
	taken := map[string]bool{}
	for _, o := range others {
		taken[o.LocalPart] = true
		for _, a := range o.Aliases {
			taken[a] = true
		}
	}
	if taken[in.LocalPart] {
		return "this address is already used on the domain"
	}
	seen := map[string]bool{in.LocalPart: true}
	clean := []string{}
	for _, a := range in.Aliases {
		a = strings.ToLower(strings.TrimSpace(a))
		if !mailLocalPart.MatchString(a) {
			return "each alias must be the part before the @, like contact"
		}
		if seen[a] {
			continue
		}
		if taken[a] {
			return "alias " + a + " is already used on the domain"
		}
		seen[a] = true
		clean = append(clean, a)
	}
	in.Aliases = clean
	return ""
}

func (s *Server) mailPasswordProblem(p string) string {
	min := 12
	if s.weakPasswords {
		min = 4
	}
	if len(p) < min || len(p) > 200 {
		return "password must be at least 12 characters"
	}
	return ""
}

// newMailPassword is 20 characters easy to type on a phone.
func newMailPassword() (string, error) {
	const chars = "abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 20)
	for i := range b {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(chars))))
		if err != nil {
			return "", err
		}
		b[i] = chars[n.Int64()]
	}
	return string(b), nil
}

func aliasesOn(domainID string, names []string) []mail.Alias {
	out := make([]mail.Alias, len(names))
	for i, n := range names {
		out[i] = mail.Alias{Name: n, DomainID: domainID}
	}
	return out
}

// handleCreateMailAccount makes a mailbox. Without a password the panel makes one and
// answers it once.
func (s *Server) handleCreateMailAccount(w http.ResponseWriter, r *http.Request) {
	var in mailAccountInput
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
	if d.ForwardOnly {
		writeError(w, http.StatusConflict, "conflict", "this domain only forwards mail: it has no mailboxes")
		return
	}
	in.LocalPart = strings.ToLower(strings.TrimSpace(in.LocalPart))
	if !mailLocalPart.MatchString(in.LocalPart) {
		invalid(w, "local_part must be the part before the @, like anna")
		return
	}
	others, err := s.domainAddresses(ctx, d.ID)
	if err != nil {
		s.internal(w, "list mailboxes", err)
		return
	}
	if msg := mailAccountProblem(&in, others); msg != "" {
		invalid(w, msg)
		return
	}
	made := ""
	if in.Password == "" {
		if made, err = newMailPassword(); err != nil {
			s.internal(w, "mail password", err)
			return
		}
		in.Password = made
	} else if msg := s.mailPasswordProblem(in.Password); msg != "" {
		invalid(w, msg)
		return
	}
	cl := s.mailClient(w, ctx)
	if cl == nil {
		return
	}
	sid, err := cl.CreateAccount(ctx, mail.NewAccount{Name: in.LocalPart, DomainID: d.StalwartID, Description: in.DisplayName,
		Password: in.Password, QuotaBytes: int64(in.QuotaMB) << 20, Aliases: aliasesOn(d.StalwartID, in.Aliases)})
	if err != nil {
		s.mailError(w, "create mailbox", err)
		return
	}
	a, err := s.store.CreateMailAccount(ctx, d.ID, store.MailAccountInput{LocalPart: in.LocalPart, DisplayName: in.DisplayName,
		QuotaMB: in.QuotaMB, Aliases: in.Aliases}, sid)
	if err != nil {
		_ = cl.DeleteAccount(context.WithoutCancel(ctx), sid)
		s.storeError(w, "create mailbox", err, "this address is already used on the domain")
		return
	}
	s.audit(r, "mail.account.create", "mail_account", a.ID, a.Address, "")
	writeJSON(w, http.StatusCreated, mailAccountJSON{MailAccount: a, Password: made})
}

func (s *Server) handleUpdateMailAccount(w http.ResponseWriter, r *http.Request) {
	var in mailAccountInput
	if !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	a, err := s.store.GetMailAccount(ctx, r.PathValue("id"))
	if s.storeError(w, "get mailbox", err, "") {
		return
	}
	if in.Password != "" || (in.LocalPart != "" && in.LocalPart != a.LocalPart) {
		invalid(w, "the address cannot change; set the password with PUT /password")
		return
	}
	in.LocalPart = a.LocalPart
	all, err := s.domainAddresses(ctx, a.DomainID)
	if err != nil {
		s.internal(w, "list mailboxes", err)
		return
	}
	others := []store.MailAccount{}
	for _, o := range all {
		if o.ID != a.ID {
			others = append(others, o)
		}
	}
	if msg := mailAccountProblem(&in, others); msg != "" {
		invalid(w, msg)
		return
	}
	d, err := s.store.GetMailDomain(ctx, a.DomainID)
	if s.storeError(w, "get mail domain", err, "") {
		return
	}
	cl := s.mailClient(w, ctx)
	if cl == nil {
		return
	}
	if in.DisplayName != a.DisplayName {
		err = cl.SetDescription(ctx, a.StalwartID, in.DisplayName)
	}
	if err == nil && in.QuotaMB != a.QuotaMB {
		err = cl.SetQuota(ctx, a.StalwartID, int64(in.QuotaMB)<<20)
	}
	if err == nil && strings.Join(in.Aliases, ",") != strings.Join(a.Aliases, ",") {
		err = cl.SetAliases(ctx, a.StalwartID, aliasesOn(d.StalwartID, in.Aliases))
	}
	if err != nil {
		s.mailError(w, "update mailbox", err)
		return
	}
	a, err = s.store.UpdateMailAccount(ctx, a.ID, store.MailAccountInput{DisplayName: in.DisplayName, QuotaMB: in.QuotaMB, Aliases: in.Aliases})
	if s.storeError(w, "update mailbox", err, "") {
		return
	}
	s.audit(r, "mail.account.update", "mail_account", a.ID, a.Address, "")
	writeJSON(w, http.StatusOK, mailAccountJSON{MailAccount: a})
}

// handleSetMailPassword replaces the mailbox's password; without one the panel makes one
// and answers it once.
func (s *Server) handleSetMailPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	a, err := s.store.GetMailAccount(ctx, r.PathValue("id"))
	if s.storeError(w, "get mailbox", err, "") {
		return
	}
	made := ""
	if in.Password == "" {
		if made, err = newMailPassword(); err != nil {
			s.internal(w, "mail password", err)
			return
		}
		in.Password = made
	} else if msg := s.mailPasswordProblem(in.Password); msg != "" {
		invalid(w, msg)
		return
	}
	cl := s.mailClient(w, ctx)
	if cl == nil {
		return
	}
	if err := cl.SetPassword(ctx, a.StalwartID, in.Password); err != nil {
		s.mailError(w, "set mailbox password", err)
		return
	}
	s.audit(r, "mail.account.password", "mail_account", a.ID, a.Address, "")
	writeJSON(w, http.StatusOK, mailAccountJSON{MailAccount: a, Password: made})
}

func (s *Server) handleDeleteMailAccount(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a, err := s.store.GetMailAccount(ctx, r.PathValue("id"))
	if s.storeError(w, "get mailbox", err, "") {
		return
	}
	cl := s.mailClient(w, ctx)
	if cl == nil {
		return
	}
	if err := cl.DeleteAccount(ctx, a.StalwartID); err != nil {
		s.mailError(w, "delete mailbox", err)
		return
	}
	if s.storeError(w, "delete mailbox", s.store.DeleteMailAccount(ctx, a.ID), "") {
		return
	}
	s.audit(r, "mail.account.delete", "mail_account", a.ID, a.Address, "")
	w.WriteHeader(http.StatusNoContent)
}
