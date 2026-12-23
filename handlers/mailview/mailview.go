package mailview

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/event"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/events"
	"app/internal/mail"
	"app/internal/proxy"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/teams"
)

type Query struct {
	Tab    string `json:"tab"`
	Domain string `json:"domain"`
}

func Index(r *web.Request) *web.Response {
	st := services.Store(r)
	cfg, err := st.GetMailServer(r)
	if err != nil {
		return web.Fail(err)
	}
	q, err := r.Query[Query]()
	if err != nil {
		return web.Fail(err)
	}
	server, err := serverProps(r, cfg)
	if err != nil {
		return web.Fail(err)
	}

	ready := cfg.Enabled && cfg.Status == store.MailReady
	tab := "domains"
	switch {
	case q.Tab == "server":
		tab = "server"
	case q.Tab == "queue" && isAdmin(r):
		tab = "queue"
	}

	props := inertia.Props{
		"tab":    tab,
		"server": server,
		"can":    inertia.Props{"admin": isAdmin(r), "server_owner": isServerOwner(r)},
	}
	if canSeeOperation(r) {
		props["operation"] = currentOperation(r)
	}
	if ready {
		switch tab {
		case "domains":
			domains, fail := DomainsProps(r)
			if fail != nil {
				return fail
			}
			maps.Copy(props, domains)
		case "queue":
			props["queue"], props["queue_error"] = queueProps(r)
		}
	}

	return inertia.Render("Mail", props)
}

type ServerInput struct {
	Enabled  bool   `json:"enabled"`
	Hostname string `json:"hostname"`
	// Webmail and HourlyLimit are left out to stay as they are.
	Webmail     *bool `json:"webmail"`
	HourlyLimit *int  `json:"hourly_limit"`
}

// UpdateServer installs the mail server or turns it off, and sets its webmail and sending
// limit. The hostname is fixed by the first setup: it is the MX of every domain.
func UpdateServer(r *web.Request) *web.Response {
	if !isServerOwner(r) {
		return web.Abort(http.StatusForbidden)
	}

	in, err := r.Bind[ServerInput]()
	if err != nil {
		return web.Fail(err)
	}

	st := services.Store(r)
	cfg, err := st.GetMailServer(r)
	if err != nil {
		return web.Fail(err)
	}
	ctl := mailController(r)
	back := web.Redirect("/mail?tab=server")
	svc := services.From(r)
	manager := svc.Proxy
	refreshProxy := func(ctx context.Context) bool {
		return manager == nil || manager.Apply(store.WithOrg(ctx, "")) == nil
	}

	if !in.Enabled {
		if svc.Mail != nil {
			svc.Mail.QueueChange(mail.Change{Action: mail.ActionDisable}, refreshProxy)
			record(r, "mail.server.disable", cfg.Hostname, "")
			return back.With("status", "mail-updated")
		}
		if err := ctl.Disable(r); err != nil {
			return back.With("status", flashError(err))
		}
		record(r, "mail.server.disable", cfg.Hostname, "")
		inBackground(r, "disable", func(ctx context.Context) error { return ctl.Run(ctx, mail.ActionDisable) })
		applyProxy(r)
		dispatchMailChanged(r)
		return back.With("status", "mail-updated")
	}

	hostname := strings.ToLower(strings.TrimSpace(in.Hostname))
	if hostname == "" {
		hostname = cfg.Hostname
	}
	if cfg.AdminUser != "" && hostname != cfg.Hostname {
		return web.Invalid("hostname", "the mail server's hostname cannot change after it is installed")
	}
	if err := proxy.ValidHost(hostname); err != nil || strings.HasPrefix(hostname, "*") {
		return web.Invalid("hostname", "hostname must be a hostname of its own like mail.example.com")
	}
	if cfg.AdminUser == "" {
		panel, _, err := st.GetSetting(r, store.SettingPanelDomain)
		if err != nil {
			return web.Fail(err)
		}
		taken, err := st.HostRouted(r, hostname)
		if err != nil {
			return web.Fail(err)
		}
		registry, err := st.GetRegistrySettings(r)
		if err != nil {
			return web.Fail(err)
		}
		objects, err := st.GetObjectStoreSettings(r)
		if err != nil {
			return web.Fail(err)
		}
		if taken || hostname == panel || registry.Enabled && hostname == registry.Domain || hostname == objects.Domain {
			return web.Invalid("hostname", "this hostname is already used by the panel or an app")
		}
	}
	if in.HourlyLimit != nil && (*in.HourlyLimit < 0 || *in.HourlyLimit > 1000000) {
		return web.Invalid("hourly_limit", "hourly_limit must be between 0 (no limit) and 1000000")
	}

	if svc.Mail != nil {
		svc.Mail.QueueChange(mail.Change{Hostname: strings.ToLower(strings.TrimSpace(in.Hostname)), Webmail: in.Webmail, HourlyLimit: in.HourlyLimit}, refreshProxy)
		if !cfg.Enabled {
			record(r, "mail.server.install", hostname, "")
		}
		if in.HourlyLimit != nil {
			record(r, "mail.limit.set", hostname, strconv.Itoa(*in.HourlyLimit))
		}
		if in.Webmail != nil {
			record(r, "mail.webmail.set", hostname, strconv.FormatBool(*in.Webmail))
		}
		return back.With("status", "mail-updated")
	}

	action := ""
	if !cfg.Enabled {
		action = mail.ActionEnable
		if cfg.AdminUser == "" {
			action = mail.ActionInstall
		}
		if _, err := ctl.Install(r, hostname); err != nil {
			return back.With("status", flashError(err))
		}
		record(r, "mail.server.install", hostname, "")
	}
	if in.HourlyLimit != nil && *in.HourlyLimit != cfg.HourlyLimit {
		if err := ctl.SetSendLimit(r, *in.HourlyLimit); err != nil {
			return back.With("status", flashError(err))
		}
		record(r, "mail.limit.set", hostname, strconv.Itoa(*in.HourlyLimit))
	}
	if in.Webmail != nil && *in.Webmail != cfg.Webmail {
		if err := ctl.SetWebmail(r, *in.Webmail); err != nil {
			return back.With("status", flashError(err))
		}
		verb := "mail.webmail.disable"
		if *in.Webmail {
			verb = "mail.webmail.enable"
		}
		record(r, verb, hostname, "")
	}

	applyProxy(r) // the mail host gets its certificate from the proxy
	if action != "" {
		inBackground(r, action, func(ctx context.Context) error { return ctl.Run(ctx, action) })
	} else {
		inBackground(r, "apply", ctl.Apply)
	}
	dispatchMailChanged(r)
	return back.With("status", "mail-updated")
}

type DomainInput struct {
	Name        string `json:"name"`
	ForwardOnly bool   `json:"forward_only"`
}

func StoreDomain(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}

	in, err := r.Bind[DomainInput]()
	if err != nil {
		return web.Fail(err)
	}
	name := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(in.Name)), ".")
	if err := proxy.ValidHost(name); err != nil || !strings.Contains(name, ".") {
		return web.Invalid("name", "name must be a domain like example.com")
	}
	st := services.Store(r)
	cfg, err := st.GetMailServer(r)
	if err != nil {
		return web.Fail(err)
	}
	if name == cfg.Hostname {
		return web.Invalid("name", "this is the mail server's own hostname")
	}
	// A name another team added and never proved is freed after a while.
	if _, err := st.ForgetStaleMailDomain(r, name, time.Now().Add(-mailProofWindow)); err != nil {
		return web.Fail(err)
	}
	if _, err := st.MailDomainByName(r, name); err == nil {
		return web.Invalid("name", "this domain is already added")
	} else if !errors.Is(err, store.ErrNotFound) {
		return web.Fail(err)
	}

	// On a panel shared by teams a team proves it owns the domain before the mail server
	// takes it; the server's own people are trusted and get it on the server at once.
	sid := ""
	var cl *mail.Client
	if svc := services.From(r); svc != nil && svc.Mail != nil && !needsDomainProof(r) {
		var fail *web.Response
		if cl, fail = readyMailClient(r); fail != nil {
			return fail
		}
		var err error
		if sid, _, err = serverDomain(r, cl, name); err != nil {
			return mailFailure(err)
		}
	}
	d, err := st.CreateMailDomain(r, name, sid, in.ForwardOnly)
	if err != nil {
		if cl != nil && sid != "" {
			_ = cl.DeleteDomain(context.WithoutCancel(r), sid)
		}
		if errors.Is(err, store.ErrConflict) {
			return web.Invalid("name", "this domain is already added")
		}
		return web.Fail(err)
	}

	if sid != "" {
		applyMail(r)
		if api := services.From(r).SettingsAPI; api != nil && isServerOwner(r) {
			if warning := api.AutoPublishMail(r.Request, teams.Actor(r), d); warning != "" {
				dispatchMailChanged(r)
				return web.Redirect("/mail?tab=domains").With("status", "mail-error: "+warning)
			}
		}
	}
	dispatchMailChanged(r)
	return web.Redirect("/mail?tab=domains")
}

// mailProofWindow is how long a team has to prove a domain before another may add it.
const mailProofWindow = 7 * 24 * time.Hour

func needsDomainProof(r *web.Request) bool {
	user := models.CurrentUser(r)
	return services.From(r).MultiTenant && (user == nil || !user.PlatformAdmin)
}

func DestroyDomain(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}
	d, fail := loadDomain(r)
	if fail != nil {
		return fail
	}
	if d.Accounts > 0 {
		return web.Abortf(http.StatusConflict, "delete the domain's mailboxes first")
	}
	st := services.Store(r)
	var cl *mail.Client
	if svc := services.From(r); svc != nil && svc.Mail != nil {
		if cl, fail = readyMailClient(r); fail != nil {
			return fail
		}
	}
	// Its forwards go with it.
	forwards, err := st.ListMailForwards(r, d.ID)
	if err != nil {
		return web.Fail(err)
	}
	for _, f := range forwards {
		if cl != nil {
			if err := cl.DeleteForward(r, f.StalwartID); err != nil && !mail.IsType(err, "notFound") {
				return mailFailure(err)
			}
		}
		if err := st.DeleteMailForward(r, f.ID); err != nil {
			return web.Fail(err)
		}
	}
	if cl != nil && !d.Pending { // a pending domain was never on the mail server
		if err := cl.DeleteDomain(r, d.StalwartID); err != nil && !mail.IsType(err, "notFound") {
			return mailFailure(err)
		}
	}
	mail.DomainWrite.Lock()
	defer mail.DomainWrite.Unlock()
	if err := st.DeleteMailDomain(r, d.ID); errors.Is(err, store.ErrConflict) {
		return web.Abortf(http.StatusConflict, "delete the domain's mailboxes first")
	} else if err != nil {
		return web.Fail(err)
	}

	applyMail(r)
	dispatchMailChanged(r)
	return web.Redirect("/mail?tab=domains")
}

func currentOperation(r *web.Request) any {
	if svc := services.From(r); svc.Mail != nil {
		if op, ok := svc.Mail.Operation(); ok {
			return op
		}
	}
	return nil
}

func canSeeOperation(r *web.Request) bool {
	return isAdmin(r) && (!services.From(r).MultiTenant || models.CurrentUser(r).PlatformAdmin)
}

// Operation answers the last install or turn-off of the mail server, or null.
func Operation(r *web.Request) *web.Response {
	if !canSeeOperation(r) {
		return web.Abort(http.StatusForbidden)
	}
	return web.JSON(map[string]any{"operation": currentOperation(r)}).WithHeader("Cache-Control", "no-store")
}

// OperationLog answers the last operation's log as lines of {at, text}.
func OperationLog(r *web.Request) *web.Response {
	if !canSeeOperation(r) {
		return web.Abort(http.StatusForbidden)
	}
	lines := []mail.LogLine{}
	if svc := services.From(r); svc.Mail != nil {
		if l := svc.Mail.OperationLog(r.URL.Query().Get("id")); l != nil {
			lines = l
		} else {
			return web.Abort(http.StatusNotFound)
		}
	}
	return web.JSON(lines).WithHeader("Cache-Control", "no-store")
}

func isAdmin(r *web.Request) bool {
	team := teams.FromContext(r)
	return team != nil && (team.Role == models.Owner || team.Role == models.Admin)
}

func dispatchMailChanged(r *web.Request) {
	if team := teams.FromContext(r); team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{
			OrgID:    team.ID,
			Resource: "mail",
		})
	}
}
