package mailview

import (
	"context"
	"net/http"
	"strings"

	"go.laravel.com/web"

	"app/internal/proxy"
	"app/internal/store"
	"app/services"
)

type RelayInput struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	TLS      bool   `json:"tls"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// UpdateRelay sends outside mail through another provider's SMTP server (Amazon SES,
// Brevo, Mailgun…), for a server whose own address mail providers do not trust. A
// password left out keeps the saved one.
func UpdateRelay(r *web.Request) *web.Response {
	if !isServerOwner(r) {
		return web.Abort(http.StatusForbidden)
	}
	in, err := r.Bind[RelayInput]()
	if err != nil {
		return web.Fail(err)
	}

	in.Host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(in.Host)), ".")
	in.Username = strings.TrimSpace(in.Username)
	if err := proxy.ValidHost(in.Host); err != nil || strings.HasPrefix(in.Host, "*") || !strings.Contains(in.Host, ".") {
		return web.Invalid("host", "host must be the relay's SMTP server, like smtp-relay.brevo.com")
	}
	if in.Port == 0 {
		in.Port = 587
	}
	if in.Port < 1 || in.Port > 65535 {
		return web.Invalid("port", "port must be between 1 and 65535")
	}
	if len(in.Username) > 256 || len(in.Password) > 512 || strings.ContainsAny(in.Username+in.Password, "\r\n") {
		return web.Invalid("password", "the username or password is too long or has a line break")
	}

	cfg, err := services.Store(r).GetMailServer(r)
	if err != nil {
		return web.Fail(err)
	}
	back := web.Redirect("/mail?tab=server")
	if !cfg.Enabled {
		return back.With("status", "mail-error: the mail server is not installed or not ready yet")
	}
	if in.Username != "" && in.Password == "" && (cfg.Relay.Password == "" || cfg.Relay.Username != in.Username) {
		return web.Invalid("password", "give the relay's password")
	}

	ctl := mailController(r)
	rl := store.MailRelay{Host: in.Host, Port: in.Port, TLS: in.TLS, Username: in.Username, Password: in.Password}
	if err := ctl.SetRelay(r, rl); err != nil {
		return back.With("status", flashError(err))
	}
	record(r, "mail.relay.set", in.Host, "")
	inBackground(r, "apply", ctl.Apply)
	dispatchMailChanged(r)
	return back.With("status", "mail-updated")
}

// DestroyRelay sends outside mail straight to each recipient's MX again.
func DestroyRelay(r *web.Request) *web.Response {
	if !isServerOwner(r) {
		return web.Abort(http.StatusForbidden)
	}
	ctl := mailController(r)
	back := web.Redirect("/mail?tab=server")
	if err := ctl.SetRelay(r, store.MailRelay{}); err != nil {
		return back.With("status", flashError(err))
	}
	record(r, "mail.relay.remove", "", "")
	inBackground(r, "apply", func(ctx context.Context) error { return ctl.Apply(ctx) })
	dispatchMailChanged(r)
	return back.With("status", "mail-updated")
}
