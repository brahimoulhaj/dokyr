package feature_test

import (
	"testing"

	"app/database/factories"
	"app/internal/store"
	"app/services"
	"app/tests"
)

func TestMailServerAndDomainsRefuseWithTheOriginalMessages(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	ctx := client.Context()
	st := services.Store(ctx)
	proj, _ := st.CreateProject(ctx, "shop", "")
	app, err := st.CreateApp(ctx, proj.ID, store.AppInput{Name: "web", SourceType: store.SourceImage, Image: "nginx", Port: 80})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateRoute(ctx, store.RouteInput{Hostname: "shop.example.com", Path: "/", AppID: app.ID}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(ctx, store.SettingPanelDomain, "panel.example.com"); err != nil {
		t.Fatal(err)
	}
	logIn(client, owner.Email)

	client.PutJSON("/mail/server", map[string]any{"enabled": true, "hostname": ""}).
		AssertInvalidMessage("hostname", "hostname must be a hostname of its own like mail.example.com")
	client.PutJSON("/mail/server", map[string]any{"enabled": true, "hostname": "*.example.com"}).
		AssertInvalidMessage("hostname", "hostname must be a hostname of its own like mail.example.com")
	client.PutJSON("/mail/server", map[string]any{"enabled": true, "hostname": "shop.example.com"}).
		AssertInvalidMessage("hostname", "this hostname is already used by the panel or an app")
	client.PutJSON("/mail/server", map[string]any{"enabled": true, "hostname": "panel.example.com"}).
		AssertInvalidMessage("hostname", "this hostname is already used by the panel or an app")

	if err := st.SetMailServer(ctx, store.MailServerSettings{Enabled: true, Hostname: "mail.example.com", AdminUser: "admin"}); err != nil {
		t.Fatal(err)
	}
	client.PutJSON("/mail/server", map[string]any{"enabled": true, "hostname": "other.example.com"}).
		AssertInvalidMessage("hostname", "the mail server's hostname cannot change after it is installed")

	client.PostJSON("/mail/domains", map[string]any{"name": "example"}).
		AssertInvalidMessage("name", "name must be a domain like example.com")
	client.PostJSON("/mail/domains", map[string]any{"name": "*.example.com"}).
		AssertInvalidMessage("name", "name must be a domain like example.com")
	client.PostJSON("/mail/domains", map[string]any{"name": "mail.example.com"}).
		AssertInvalidMessage("name", "this is the mail server's own hostname")
	client.WithoutRedirects().PostJSON("/mail/domains", map[string]any{"name": "Example.com."}).AssertStatus(302)
	client.PostJSON("/mail/domains", map[string]any{"name": "example.com"}).
		AssertInvalidMessage("name", "this domain is already added")
}
