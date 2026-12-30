package api

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"

	"panel/internal/mail"
	"panel/internal/notify"
	"panel/internal/store"
)

// ---- app passwords

type appPasswordJSON struct {
	mail.AppPassword
	Secret string `json:"secret,omitempty"` // shown once, when made
}

func (s *Server) handleListAppPasswords(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a, err := s.store.GetMailAccount(ctx, r.PathValue("id"))
	if s.storeError(w, "get mailbox", err, "") {
		return
	}
	cl := s.mailClient(w, ctx)
	if cl == nil {
		return
	}
	list, err := cl.AppPasswords(ctx, a.StalwartID)
	if err != nil {
		s.mailError(w, "list app passwords", err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateAppPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Description string `json:"description"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Description = strings.TrimSpace(in.Description)
	if in.Description == "" || len(in.Description) > 64 {
		invalid(w, "name the device or app, in at most 64 characters")
		return
	}
	ctx := r.Context()
	a, err := s.store.GetMailAccount(ctx, r.PathValue("id"))
	if s.storeError(w, "get mailbox", err, "") {
		return
	}
	cl := s.mailClient(w, ctx)
	if cl == nil {
		return
	}
	id, secret, err := cl.CreateAppPassword(ctx, a.StalwartID, in.Description)
	if err != nil {
		s.mailError(w, "create app password", err)
		return
	}
	s.audit(r, "mail.app_password.create", "mail_account", a.ID, a.Address, in.Description)
	writeJSON(w, http.StatusCreated, appPasswordJSON{AppPassword: mail.AppPassword{ID: id, Description: in.Description}, Secret: secret})
}

func (s *Server) handleDeleteAppPassword(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a, err := s.store.GetMailAccount(ctx, r.PathValue("id"))
	if s.storeError(w, "get mailbox", err, "") {
		return
	}
	cl := s.mailClient(w, ctx)
	if cl == nil {
		return
	}
	if err := cl.DeleteAppPassword(ctx, a.StalwartID, r.PathValue("password")); err != nil {
		s.mailError(w, "delete app password", err)
		return
	}
	s.audit(r, "mail.app_password.delete", "mail_account", a.ID, a.Address, "")
	w.WriteHeader(http.StatusNoContent)
}

// ---- apps that send mail

// The variables "Connect mail" sets on an app. SMTP_SECURE is false: port 587 starts
// plain and switches to TLS (STARTTLS), which is what "secure: false" means to most
// libraries (nodemailer, Django's EMAIL_USE_TLS is the STARTTLS one).
var smtpVars = []string{"SMTP_HOST", "SMTP_PORT", "SMTP_SECURE", "SMTP_USER", "SMTP_PASSWORD", "SMTP_FROM"}

type appMailJSON struct {
	Connected bool               `json:"connected"`
	Account   *store.MailAccount `json:"account,omitempty"`
	Variables []string           `json:"variables"`
}

// savedInput is the app as it is, to change a few of its fields.
func savedInput(a store.App) store.AppInput {
	return store.AppInput{
		Mounts: a.Mounts, Processes: a.Processes, Environment: maps.Clone(a.Environment), EnvMeta: maps.Clone(a.EnvMeta), EnvOrder: a.EnvOrder,
		Name: a.Name, SourceType: a.SourceType, Image: a.Image, RegistryID: a.RegistryID, Git: a.Git, WatchPaths: a.WatchPaths,
		StartCommand: a.StartCommand, Port: a.Port, PortAuto: a.PortAuto, CPULimit: a.CPULimit, MemoryMB: a.MemoryMB, Ports: a.Ports, Aliases: a.Aliases, RunAs: a.RunAs, Groups: a.Groups,
	}
}

func (s *Server) handleGetAppMail(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	out := appMailJSON{Variables: smtpVars}
	l, err := s.store.GetMailAppLink(ctx, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusOK, out)
		return
	}
	if err != nil {
		s.internal(w, "app mail", err)
		return
	}
	a, err := s.store.GetMailAccount(ctx, l.AccountID)
	if err != nil {
		s.internal(w, "app mail", err)
		return
	}
	out.Connected, out.Account = true, &a
	writeJSON(w, http.StatusOK, out)
}

// handleConnectAppMail gives the app an address to send from: the mailbox local_part on
// the domain, made (as an app's sending account) when it does not exist, and an app
// password of its own. The SMTP_* variables are set on the app; they apply at its next
// deployment. Connecting again replaces the app's earlier password.
func (s *Server) handleConnectAppMail(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DomainID  string `json:"domain_id"`
		LocalPart string `json:"local_part"`
		FromName  string `json:"from_name"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	app, err := s.store.GetApp(ctx, r.PathValue("id"))
	if s.storeError(w, "get app", err, "") {
		return
	}
	d, err := s.store.GetMailDomain(ctx, in.DomainID)
	if err != nil {
		invalid(w, "choose a mail domain")
		return
	}
	in.LocalPart = strings.ToLower(strings.TrimSpace(in.LocalPart))
	if in.LocalPart == "" {
		in.LocalPart = "noreply"
	}
	in.FromName = strings.TrimSpace(in.FromName)
	if !mailLocalPart.MatchString(in.LocalPart) {
		invalid(w, "local_part must be the part before the @, like anna")
		return
	}
	if len(in.FromName) > 100 || strings.ContainsAny(in.FromName, "<>\"\r\n") {
		invalid(w, "from_name must be at most 100 characters, without < > or quotes")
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
	if !s.ownAddress(w, r, app.ID, d.ID, in.LocalPart) {
		return
	}
	acc, made, ok := s.sendingAccount(w, ctx, cl, d, in.LocalPart, app.Name, app.ID)
	if !ok {
		return
	}
	pwID, secret, err := cl.CreateAppPassword(ctx, acc.StalwartID, "app "+app.Name)
	if err != nil {
		if made {
			_ = cl.DeleteAccount(context.WithoutCancel(ctx), acc.StalwartID)
			_ = s.store.DeleteMailAccount(context.WithoutCancel(ctx), acc.ID)
		}
		s.mailError(w, "create app password", err)
		return
	}
	// The password it had before, from an earlier connection, stops working.
	if old, err := s.store.GetMailAppLink(ctx, app.ID); err == nil {
		if oldAcc, err := s.store.GetMailAccount(ctx, old.AccountID); err == nil {
			_ = cl.DeleteAppPassword(ctx, oldAcc.StalwartID, old.AppPasswordID)
		}
	}
	if err := s.store.SetMailAppLink(ctx, store.MailAppLink{AppID: app.ID, AccountID: acc.ID, AppPasswordID: pwID}); err != nil {
		s.internal(w, "app mail", err)
		return
	}
	from := acc.Address
	if in.FromName != "" {
		from = in.FromName + " <" + acc.Address + ">"
	}
	env := map[string]string{
		"SMTP_HOST": cfg.Hostname, "SMTP_PORT": "587", "SMTP_SECURE": "false",
		"SMTP_USER": acc.Address, "SMTP_PASSWORD": secret, "SMTP_FROM": from,
	}
	input := savedInput(app)
	for key, value := range env {
		input.Environment[key] = value
		if key == "SMTP_PASSWORD" {
			input.EnvMeta[key] = store.EnvVarMeta{Scope: store.EnvScopeRuntime, Secret: true}
		} else {
			delete(input.EnvMeta, key)
		}
	}
	if !validApp(w, input) {
		return
	}
	if _, err := s.store.UpdateApp(ctx, app.ID, input); s.storeError(w, "update app", err, "") {
		return
	}
	s.audit(r, "app.connect_mail", "app", app.ID, app.Name, acc.Address)
	writeJSON(w, http.StatusOK, appMailJSON{Connected: true, Account: &acc, Variables: smtpVars})
}

// ownAddress answers 403 and reports false when the caller, limited to some projects,
// picked an address that is already someone's: the app password would open that mailbox.
// The one the app sends as now is fine.
func (s *Server) ownAddress(w http.ResponseWriter, r *http.Request, appID, domainID, localPart string) bool {
	ctx := r.Context()
	if !store.ProjectLimited(ctx) {
		return true
	}
	accounts, err := s.store.ListMailAccounts(ctx, domainID)
	if err != nil {
		s.internal(w, "list mailboxes", err)
		return false
	}
	link, err := s.store.GetMailAppLink(ctx, appID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		s.internal(w, "app mail", err)
		return false
	}
	for _, a := range accounts {
		if a.LocalPart == localPart && a.ID != link.AccountID {
			writeError(w, http.StatusForbidden, "forbidden", "this address is already in use; choose another one, or ask an admin")
			return false
		}
	}
	return true
}

// sendingAccount is the mailbox local_part on the domain that an app sends as: an
// existing one of that address, or a new sending account (made says so). It writes the
// error itself when it cannot.
func (s *Server) sendingAccount(w http.ResponseWriter, ctx context.Context, cl *mail.Client, d store.MailDomain, localPart, name, appID string) (acc store.MailAccount, made, ok bool) {
	if pendingDomain(w, d) {
		return acc, false, false
	}
	if d.ForwardOnly {
		writeError(w, http.StatusConflict, "conflict", "this domain only forwards mail: it has no mailboxes")
		return acc, false, false
	}
	forwards, err := s.store.ListMailForwards(ctx, d.ID)
	if err != nil {
		s.internal(w, "list forwards", err)
		return acc, false, false
	}
	for _, f := range forwards {
		if f.LocalPart == localPart {
			invalid(w, "this address forwards mail elsewhere: pick another one")
			return acc, false, false
		}
	}
	accounts, err := s.store.ListMailAccounts(ctx, d.ID)
	if err != nil {
		s.internal(w, "list mailboxes", err)
		return acc, false, false
	}
	for _, a := range accounts {
		if a.LocalPart == localPart {
			acc = a
		} else if slices.Contains(a.Aliases, localPart) {
			invalid(w, "this address is an alias of "+a.Address+": send as that mailbox")
			return acc, false, false
		}
	}
	if acc.ID != "" {
		return acc, false, true
	}
	secret, err := newMailPassword() // never shown: the app signs in with its app password
	if err != nil {
		s.internal(w, "mail password", err)
		return acc, false, false
	}
	sid, err := cl.CreateAccount(ctx, mail.NewAccount{Name: localPart, DomainID: d.StalwartID, Description: name, Password: secret})
	if err != nil {
		s.mailError(w, "create mailbox", err)
		return acc, false, false
	}
	acc, err = s.store.CreateMailAccount(ctx, d.ID, store.MailAccountInput{LocalPart: localPart, DisplayName: name, Kind: store.MailApp, AppID: appID}, sid)
	if err != nil {
		_ = cl.DeleteAccount(context.WithoutCancel(ctx), sid)
		s.storeError(w, "create mailbox", err, "this address is already used on the domain")
		return acc, false, false
	}
	return acc, true, true
}

// handleDisconnectAppMail revokes the app's password and removes its SMTP_* variables.
// A sending account made for the app goes too, when no other app sends as it.
func (s *Server) handleDisconnectAppMail(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	app, err := s.store.GetApp(ctx, r.PathValue("id"))
	if s.storeError(w, "get app", err, "") {
		return
	}
	l, err := s.store.GetMailAppLink(ctx, app.ID)
	if s.storeError(w, "app mail", err, "") {
		return
	}
	acc, err := s.store.GetMailAccount(ctx, l.AccountID)
	if s.storeError(w, "get mailbox", err, "") {
		return
	}
	cl := s.mailClient(w, ctx)
	if cl == nil {
		return
	}
	if err := cl.DeleteAppPassword(ctx, acc.StalwartID, l.AppPasswordID); err != nil {
		s.mailError(w, "delete app password", err)
		return
	}
	if err := s.store.DeleteMailAppLink(ctx, app.ID); err != nil {
		s.internal(w, "app mail", err)
		return
	}
	if acc.Kind == store.MailApp && acc.AppID == app.ID {
		if others, err := s.store.MailAppLinks(ctx, acc.ID); err == nil && len(others) == 0 {
			if err := cl.DeleteAccount(ctx, acc.StalwartID); err == nil {
				_ = s.store.DeleteMailAccount(ctx, acc.ID)
			}
		}
	}
	input := savedInput(app)
	for _, key := range smtpVars {
		delete(input.Environment, key)
		delete(input.EnvMeta, key)
	}
	if _, err := s.store.UpdateApp(ctx, app.ID, input); s.storeError(w, "update app", err, "") {
		return
	}
	s.audit(r, "app.disconnect_mail", "app", app.ID, app.Name, acc.Address)
	w.WriteHeader(http.StatusNoContent)
}

// ---- the panel's own alerts

// handleMailNotificationChannel makes an email notification channel that sends as the
// mailbox, through the mail server, with an app password of its own.
func (s *Server) handleMailNotificationChannel(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		To   string `json:"to"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	a, err := s.store.GetMailAccount(ctx, r.PathValue("id"))
	if s.storeError(w, "get mailbox", err, "") {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		in.Name = "Email from " + a.Address
	}
	if len(in.Name) > 64 {
		invalid(w, "enter a name of at most 64 characters")
		return
	}
	mcfg, err := s.store.GetMailServer(ctx)
	if err != nil {
		s.internal(w, "mail server settings", err)
		return
	}
	cl := s.mailClient(w, ctx)
	if cl == nil {
		return
	}
	cfg := map[string]string{"host": mcfg.Hostname, "port": "587", "security": "starttls", "username": a.Address, "from": a.Address, "to": in.To}
	if _, err := notify.Merge("email", nil, cfg); s.notifyError(w, err) {
		return
	}
	pwID, secret, err := cl.CreateAppPassword(ctx, a.StalwartID, "panel alerts")
	if err != nil {
		s.mailError(w, "create app password", err)
		return
	}
	cfg["password"] = secret
	cfg, err = notify.Merge("email", nil, cfg)
	if err == nil {
		var c store.NotificationChannel
		if c, err = s.store.CreateNotificationChannel(ctx, in.Name, "email", cfg); err == nil {
			s.audit(r, "notification.channel_create", "notification_channel", c.ID, c.Name, "mail "+a.Address)
			writeJSON(w, http.StatusCreated, toChannelJSON(c))
			return
		}
	}
	_ = cl.DeleteAppPassword(context.WithoutCancel(ctx), a.StalwartID, pwID)
	s.notifyError(w, err)
}

// forgetAppMail revokes the mail password of an app about to be deleted, and its own
// sending account when nothing else sends as it. Best effort: the app goes anyway.
func (s *Server) forgetAppMail(ctx context.Context, appID string) {
	l, err := s.store.GetMailAppLink(ctx, appID)
	if err != nil || s.mail == nil {
		return
	}
	cl, err := s.mail.Client(ctx)
	if err != nil {
		return
	}
	acc, err := s.store.GetMailAccount(ctx, l.AccountID)
	if err != nil {
		return
	}
	if err := cl.DeleteAppPassword(ctx, acc.StalwartID, l.AppPasswordID); err != nil {
		s.log.Warn("revoke app mail password", "app", appID, "error", err)
		return
	}
	_ = s.store.DeleteMailAppLink(ctx, appID)
	if acc.Kind == store.MailApp && acc.AppID == appID {
		if others, err := s.store.MailAppLinks(ctx, acc.ID); err == nil && len(others) == 0 {
			if err := cl.DeleteAccount(ctx, acc.StalwartID); err == nil {
				_ = s.store.DeleteMailAccount(ctx, acc.ID)
			}
		}
	}
}

// ---- SMTP for apps hosted elsewhere

type smtpCredentialsJSON struct {
	Account  store.MailAccount `json:"account"`
	Host     string            `json:"host"`
	Port     int               `json:"port"`     // STARTTLS
	PortTLS  int               `json:"port_tls"` // TLS from the start
	Username string            `json:"username"`
	Password string            `json:"password"` // an app password, shown once
	From     string            `json:"from"`
}

// handleCreateDomainSMTP gives an app that runs somewhere else what it needs to send
// mail from the domain: the mailbox local_part (made as a sending account when it does
// not exist) and a new app password named after the app, revoked from the mailbox's
// App passwords.
func (s *Server) handleCreateDomainSMTP(w http.ResponseWriter, r *http.Request) {
	var in struct {
		LocalPart   string `json:"local_part"`
		Description string `json:"description"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.LocalPart = strings.ToLower(strings.TrimSpace(in.LocalPart))
	if in.LocalPart == "" {
		in.LocalPart = "noreply"
	}
	in.Description = strings.TrimSpace(in.Description)
	if !mailLocalPart.MatchString(in.LocalPart) {
		invalid(w, "local_part must be the part before the @, like anna")
		return
	}
	if in.Description == "" || len(in.Description) > 64 {
		invalid(w, "name the device or app, in at most 64 characters")
		return
	}
	ctx := r.Context()
	d, err := s.store.GetMailDomain(ctx, r.PathValue("id"))
	if s.storeError(w, "get mail domain", err, "") {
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
	acc, made, ok := s.sendingAccount(w, ctx, cl, d, in.LocalPart, in.Description, "")
	if !ok {
		return
	}
	_, secret, err := cl.CreateAppPassword(ctx, acc.StalwartID, in.Description)
	if err != nil {
		if made {
			_ = cl.DeleteAccount(context.WithoutCancel(ctx), acc.StalwartID)
			_ = s.store.DeleteMailAccount(context.WithoutCancel(ctx), acc.ID)
		}
		s.mailError(w, "create app password", err)
		return
	}
	s.audit(r, "mail.smtp.create", "mail_account", acc.ID, acc.Address, in.Description)
	writeJSON(w, http.StatusCreated, smtpCredentialsJSON{
		Account: acc, Host: cfg.Hostname, Port: 587, PortTLS: 465,
		Username: acc.Address, Password: secret, From: acc.Address,
	})
}
