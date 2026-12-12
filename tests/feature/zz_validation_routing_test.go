package feature_test

import (
	"testing"

	"app/database/factories"
	"app/internal/store"
	"app/services"
	"app/tests"
)

func TestRoutingRefusesWithTheOriginalMessages(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	ctx := client.Context()
	st := services.Store(ctx)
	proj, err := st.CreateProject(ctx, "shop", "")
	if err != nil {
		t.Fatal(err)
	}
	app, err := st.CreateApp(ctx, proj.ID, store.AppInput{Name: "web", SourceType: store.SourceImage, Image: "nginx", Port: 80})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(ctx, store.SettingPanelDomain, "panel.example.com"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetRegistrySettings(ctx, store.RegistrySettings{Enabled: true, Domain: "registry.example.com"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetObjectStoreSettings(ctx, store.ObjectStoreSettings{Domain: "s3.example.com"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateRedirect(ctx, "www.example.com", "example.com", ""); err != nil {
		t.Fatal(err)
	}
	logIn(client, owner.Email)

	cases := []struct {
		name    string
		body    map[string]any
		field   string
		message string
	}{
		{"bad host", map[string]any{"hostname": "shop", "app_id": app.ID},
			"hostname", "hostname must be a name like shop.example.com, or *.example.com for every other name under example.com (no port)"},
		{"port in host", map[string]any{"hostname": "shop.example.com:8080", "app_id": app.ID},
			"hostname", "hostname must be a name like shop.example.com, or *.example.com for every other name under example.com (no port)"},
		{"bad path", map[string]any{"hostname": "shop.example.com", "path": "/a b", "app_id": app.ID},
			"path", "path must be / or a prefix like /api (letters, digits, - . _ ~ between slashes)"},
		{"bad tls", map[string]any{"hostname": "shop.example.com", "app_id": app.ID, "tls_mode": "nope"},
			"tls_mode", `tls_mode must be "auto" or "http_only"`},
		{"unknown app", map[string]any{"hostname": "shop.example.com", "app_id": "missing"},
			"app_id", "app_id must be an existing app"},
		{"panel domain", map[string]any{"hostname": "panel.example.com", "app_id": app.ID},
			"hostname", "this hostname is the panel's own domain"},
		{"registry domain", map[string]any{"hostname": "registry.example.com", "app_id": app.ID},
			"hostname", "this hostname is the built-in registry's domain"},
		{"storage domain", map[string]any{"hostname": "s3.example.com", "app_id": app.ID},
			"hostname", "this hostname is the built-in storage's domain"},
		{"redirect", map[string]any{"hostname": "www.example.com", "app_id": app.ID},
			"hostname", "this hostname redirects to another; remove the redirect first"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			client.PostJSON("/routing", c.body).AssertInvalidMessage(c.field, c.message)
		})
	}

	// An address is split into hostname and path, and the path is normalised.
	client.WithoutRedirects().PostJSON("/routing", map[string]any{"hostname": "https://Shop.Example.com/api/", "app_id": app.ID}).AssertStatus(302)
	routes, err := st.AllRoutes(ctx)
	if err != nil || len(routes) != 1 || routes[0].Hostname != "shop.example.com" || routes[0].Path != "/api" {
		t.Fatalf("unexpected routes: %+v (%v)", routes, err)
	}
	client.PostJSON("/routing", map[string]any{"hostname": "shop.example.com", "path": "/api", "app_id": app.ID}).
		AssertInvalidMessage("hostname", "shop.example.com already routes /api")
}

func TestAppRoutesRefuseWithTheOriginalMessages(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	ctx := client.Context()
	st := services.Store(ctx)
	proj, _ := st.CreateProject(ctx, "shop", "")
	app, err := st.CreateApp(ctx, proj.ID, store.AppInput{Name: "web", SourceType: store.SourceImage, Image: "nginx", Port: 80})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(ctx, store.SettingPanelDomain, "panel.example.com"); err != nil {
		t.Fatal(err)
	}
	logIn(client, owner.Email)
	url := "/projects/" + proj.ID + "/apps/" + app.ID + "/routes"

	client.PostJSON(url, map[string]any{"hostname": "nope"}).
		AssertInvalidMessage("hostname", "hostname must be a name like shop.example.com, or *.example.com for every other name under example.com (no port)")
	client.WithoutRedirects().PostJSON(url, map[string]any{"hostname": "shop.example.com", "path": "api"}).AssertStatus(302)
	client.PostJSON(url, map[string]any{"hostname": "shop.example.com", "path": "bad path"}).
		AssertInvalidMessage("path", "path must be / or a prefix like /api (letters, digits, - . _ ~ between slashes)")
	client.PostJSON(url, map[string]any{"hostname": "panel.example.com"}).
		AssertInvalidMessage("hostname", "this hostname is the panel's own domain")
	client.PostJSON(url, map[string]any{"hostname": "shop.example.com", "path": "/api"}).
		AssertInvalidMessage("hostname", "shop.example.com already routes /api")
	client.PatchJSON("/projects/"+proj.ID+"/route-hosts/shop.example.com", map[string]any{"tls_mode": "nope"}).
		AssertInvalidMessage("tls_mode", `tls_mode must be "auto" or "http_only"`)
}

func TestMaintainerCannotRouteAFormerPanelDomain(t *testing.T) {
	client := tests.New(t)
	maintainer := client.Create(factories.User.State(factories.Maintainer))
	admin := client.Create(factories.User.State(factories.Admin))
	ctx := client.Context()
	st := services.Store(ctx)
	proj, _ := st.CreateProject(ctx, "shop", "")
	app, err := st.CreateApp(ctx, proj.ID, store.AppInput{Name: "web", SourceType: store.SourceImage, Image: "nginx", Port: 80})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(ctx, store.SettingPanelRetired, `["old.example.com","app.old.example.com"]`); err != nil {
		t.Fatal(err)
	}

	asMaintainer := client.ActingAs(&maintainer)
	asMaintainer.PostJSON("/routing", map[string]any{"hostname": "old.example.com", "app_id": app.ID}).
		AssertInvalidMessage("hostname", "old.example.com used to be the panel's own domain; ask an admin to add it")
	asMaintainer.PostJSON("/routing", map[string]any{"hostname": "*.old.example.com", "app_id": app.ID}).
		AssertInvalidMessage("hostname", "app.old.example.com used to be the panel's own domain; ask an admin to add this wildcard route")
	client.ActingAs(&admin).WithoutRedirects().PostJSON("/routing", map[string]any{"hostname": "old.example.com", "app_id": app.ID}).AssertStatus(302)
}
