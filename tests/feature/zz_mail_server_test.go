package feature_test

import (
	"testing"

	"app/database/factories"
	"app/internal/store"
	"app/services"
	"app/tests"
)

func TestMailServerInstallWebmailLimitAndTurnOff(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	admin := client.Create(factories.User.State(factories.Admin))
	ctx := client.Context()
	st := services.Store(ctx)

	client.ActingAs(&admin).WithoutRedirects().PutJSON("/mail/server", map[string]any{"enabled": true, "hostname": "mail.example.com"}).AssertForbidden()

	as := client.ActingAs(&owner)
	as.Get("/mail").AssertOK().AssertInertia("Mail").
		AssertProp("server.enabled", false).
		AssertProp("tab", "domains")

	as.WithoutRedirects().PutJSON("/mail/server", map[string]any{"enabled": true, "hostname": "Mail.Example.com", "webmail": true, "hourly_limit": 200}).AssertStatus(302)
	cfg, err := st.GetMailServer(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Enabled || cfg.Hostname != "mail.example.com" || !cfg.Webmail || cfg.HourlyLimit != 200 {
		t.Fatalf("settings = %+v", cfg)
	}

	as.Get("/mail?tab=server").AssertOK().AssertInertia("Mail").
		AssertProp("tab", "server").
		AssertProp("server.hostname", "mail.example.com").
		AssertProp("server.webmail", true).
		AssertProp("server.webmail_url", "https://mail.example.com/webmail/").
		AssertProp("server.hourly_limit", 200).
		AssertProp("can.server_owner", true)

	as.PutJSON("/mail/server", map[string]any{"enabled": true, "hourly_limit": -1}).
		AssertInvalidMessage("hourly_limit", "hourly_limit must be between 0 (no limit) and 1000000")

	as.WithoutRedirects().PutJSON("/mail/server", map[string]any{"enabled": true, "webmail": false, "hourly_limit": 0}).AssertStatus(302)
	if cfg, _ = st.GetMailServer(ctx); cfg.Webmail || cfg.HourlyLimit != 0 {
		t.Fatalf("settings = %+v", cfg)
	}

	as.WithoutRedirects().PutJSON("/mail/server", map[string]any{"enabled": false}).AssertStatus(302)
	if cfg, _ = st.GetMailServer(ctx); cfg.Enabled {
		t.Fatalf("still enabled: %+v", cfg)
	}
}

func TestMailRelayValidatesAndKeepsItsPassword(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	admin := client.Create(factories.User.State(factories.Admin))
	ctx := client.Context()
	st := services.Store(ctx)
	as := client.ActingAs(&owner)

	// Off: the relay has nowhere to go.
	as.WithoutRedirects().PutJSON("/mail/relay", map[string]any{"host": "smtp-relay.brevo.com"}).AssertStatus(302)
	if cfg, _ := st.GetMailServer(ctx); cfg.Relay.Host != "" {
		t.Fatalf("relay saved while the server is off: %+v", cfg.Relay)
	}

	if err := st.SetMailServer(ctx, store.MailServerSettings{Enabled: true, Status: store.MailReady, Hostname: "mail.example.com", AdminUser: "admin"}); err != nil {
		t.Fatal(err)
	}

	as.PutJSON("/mail/relay", map[string]any{"host": "localhost"}).
		AssertInvalidMessage("host", "host must be the relay's SMTP server, like smtp-relay.brevo.com")
	as.PutJSON("/mail/relay", map[string]any{"host": "smtp-relay.brevo.com", "port": 70000}).
		AssertInvalidMessage("port", "port must be between 1 and 65535")
	as.PutJSON("/mail/relay", map[string]any{"host": "smtp-relay.brevo.com", "username": "me@x.com"}).
		AssertInvalidMessage("password", "give the relay's password")
	as.PutJSON("/mail/relay", map[string]any{"host": "smtp-relay.brevo.com", "username": "me@x.com", "password": "a\nb"}).
		AssertInvalidMessage("password", "the username or password is too long or has a line break")

	// (Tests run without an encryption key, so a relay with a password cannot be saved here.)
	as.WithoutRedirects().PutJSON("/mail/relay", map[string]any{"host": "SMTP-Relay.Brevo.com."}).AssertStatus(302)
	as.Get("/mail?tab=server").AssertInertia("Mail").
		AssertProp("server.relay.host", "smtp-relay.brevo.com").
		AssertProp("server.relay.port", 587).
		AssertProp("server.relay.has_password", false)

	as.WithoutRedirects().PutJSON("/mail/relay", map[string]any{"host": "smtp-relay.brevo.com", "port": 465, "tls": true}).AssertStatus(302)
	cfg, _ := st.GetMailServer(ctx)
	if cfg.Relay.Port != 465 || !cfg.Relay.TLS {
		t.Fatalf("relay = %+v", cfg.Relay)
	}

	client.ActingAs(&admin).PutJSON("/mail/relay", map[string]any{"host": "smtp-relay.brevo.com"}).AssertForbidden()
	client.ActingAs(&admin).DeleteJSON("/mail/relay").AssertForbidden()

	as.WithoutRedirects().DeleteJSON("/mail/relay").AssertStatus(302)
	if cfg, _ = st.GetMailServer(ctx); cfg.Relay.Host != "" {
		t.Fatalf("relay = %+v", cfg.Relay)
	}
}

func TestMailQueueIsForAdminsAndNeedsTheServer(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	maintainer := client.Create(factories.User.State(factories.Maintainer))
	ctx := client.Context()
	if err := services.Store(ctx).SetMailServer(ctx, store.MailServerSettings{Enabled: true, Status: store.MailReady, Hostname: "mail.example.com", AdminUser: "admin"}); err != nil {
		t.Fatal(err)
	}

	client.ActingAs(&owner).Get("/mail?tab=queue").AssertOK().AssertInertia("Mail").
		AssertProp("tab", "queue").
		AssertProp("queue_error", "the mail server is not available")
	client.ActingAs(&maintainer).Get("/mail?tab=queue").AssertOK().AssertInertia("Mail").
		AssertProp("tab", "domains")

	client.ActingAs(&maintainer).WithoutRedirects().PostJSON("/mail/queue/q1/retry", map[string]any{}).AssertForbidden()
	client.ActingAs(&maintainer).WithoutRedirects().DeleteJSON("/mail/queue/q1").AssertForbidden()
	client.ActingAs(&owner).WithoutRedirects().PostJSON("/mail/queue/q1/retry", map[string]any{}).AssertRedirect("/mail?tab=queue")
}
