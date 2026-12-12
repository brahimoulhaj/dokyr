package mailview

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"go.laravel.com/web"

	"app/internal/mail"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/teams"
)

// serverProps is the mail server as the Mail page shows it.
func serverProps(r *web.Request, cfg store.MailServerSettings) (map[string]any, error) {
	svc := services.From(r)
	out := map[string]any{
		"enabled":       cfg.Enabled,
		"status":        cfg.Status,
		"state":         "",
		"hostname":      cfg.Hostname,
		"last_error":    cfg.LastError,
		"ports":         mail.Ports,
		"internal_host": "",
		"webmail":       false,
		"hourly_limit":  cfg.HourlyLimit,
	}
	if svc.Mail != nil {
		out["state"] = svc.Mail.State(r)
		out["internal_host"] = svc.Mail.Host()
	}
	if cfg.Hostname != "" {
		// The container answers to its hostname on the shared network too, and its certificate matches it.
		out["internal_host"] = cfg.Hostname
	}
	if cfg.Enabled && cfg.Webmail {
		out["webmail"] = true
		out["webmail_url"] = svc.RoutePorts.URL(store.Route{Hostname: cfg.Hostname, Path: mail.WebmailPath}) + "/"
		if svc.Mail != nil {
			out["webmail_state"] = svc.Mail.WebmailState(r)
		}
	}
	if rl := cfg.Relay; rl.Host != "" {
		out["relay"] = map[string]any{
			"host":         rl.Host,
			"port":         rl.Port,
			"tls":          rl.TLS,
			"username":     rl.Username,
			"has_password": rl.Password != "",
		}
	}
	if !cfg.Enabled {
		out["status"] = ""
	}
	if cfg.Hostname == "" {
		domain, _, err := services.Store(r).GetSetting(r, store.SettingPanelDomain)
		if err != nil {
			return nil, err
		}
		if domain != "" {
			out["suggested_hostname"] = "mail." + domain
		}
	}
	return out, nil
}

// controller is what the handlers ask of the mail server. Without one (a panel whose
// services are not running) the settings are only saved.
type controller interface {
	Install(ctx context.Context, hostname string) (store.MailServerSettings, error)
	Disable(ctx context.Context) error
	SetWebmail(ctx context.Context, on bool) error
	SetRelay(ctx context.Context, rl store.MailRelay) error
	SetSendLimit(ctx context.Context, perHour int) error
	Run(ctx context.Context, action string) error
	Apply(ctx context.Context) error
}

func mailController(r *web.Request) controller {
	if svc := services.From(r); svc.Mail != nil {
		return svc.Mail
	}
	return savedOnly{services.Store(r)}
}

type savedOnly struct{ st *store.Store }

func (s savedOnly) change(ctx context.Context, f func(*store.MailServerSettings)) error {
	cfg, err := s.st.GetMailServer(ctx)
	if err != nil {
		return err
	}
	f(&cfg)
	return s.st.SetMailServer(ctx, cfg)
}

func (s savedOnly) Install(ctx context.Context, hostname string) (store.MailServerSettings, error) {
	cfg, err := s.st.GetMailServer(ctx)
	if err != nil {
		return cfg, err
	}
	if cfg.AdminUser == "" {
		cfg.Hostname = hostname
	}
	cfg.Enabled, cfg.Status, cfg.LastError = true, store.MailReady, ""
	return cfg, s.st.SetMailServer(ctx, cfg)
}

func (s savedOnly) Disable(ctx context.Context) error {
	return s.change(ctx, func(c *store.MailServerSettings) { c.Enabled, c.Status = false, "" })
}

func (s savedOnly) SetWebmail(ctx context.Context, on bool) error {
	return s.change(ctx, func(c *store.MailServerSettings) { c.Webmail = on })
}

func (s savedOnly) SetRelay(ctx context.Context, rl store.MailRelay) error {
	return s.change(ctx, func(c *store.MailServerSettings) {
		if rl.Host != "" && rl.Password == "" && rl.Username == c.Relay.Username {
			rl.Password = c.Relay.Password
		}
		c.Relay = rl
	})
}

func (s savedOnly) SetSendLimit(ctx context.Context, perHour int) error {
	return s.change(ctx, func(c *store.MailServerSettings) { c.HourlyLimit = perHour })
}

func (savedOnly) Run(context.Context, string) error { return nil }
func (savedOnly) Apply(context.Context) error       { return nil }

// inBackground sets the mail server up without holding the request: pulling the image and
// the first setup take a minute, and the page follows along through the operation.
func inBackground(r *web.Request, what string, f func(ctx context.Context) error) {
	base := context.WithoutCancel(r)
	go func() {
		ctx, cancel := context.WithTimeout(base, 10*time.Minute)
		defer cancel()
		if err := f(ctx); err != nil {
			slog.Warn("mail server", "action", what, "error", err)
		}
	}()
}

func applyProxy(r *web.Request) {
	if svc := services.From(r); svc.Proxy != nil {
		services.QueueProxy(r)
	}
}

func record(r *web.Request, action, target, detail string) {
	user := models.CurrentUser(r)
	if user == nil {
		return
	}
	err := services.Store(r).AddEvent(r, store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     action,
		TargetType: "mail_server",
		TargetName: target,
		Detail:     detail,
	})
	if err != nil {
		slog.ErrorContext(r, "record event", "action", action, "error", err)
	}
}

// isServerOwner: the server's owner may install, turn off and configure the mail server.
// On a panel shared by several teams that is the platform admin.
func isServerOwner(r *web.Request) bool {
	team := teams.FromContext(r)
	user := models.CurrentUser(r)
	if team == nil || team.Role != models.Owner || user == nil {
		return false
	}
	return !services.From(r).MultiTenant || user.PlatformAdmin
}

func flashError(err error) string {
	return "mail-error: " + strings.TrimSpace(err.Error())
}
