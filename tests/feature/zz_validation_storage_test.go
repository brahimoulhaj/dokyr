package feature_test

import (
	"testing"

	"app/database/factories"
	"app/internal/store"
	"app/services"
	"app/tests"
)

func TestObjectStoreRefusesWithTheOriginalMessages(t *testing.T) {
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
	if err := st.SetRegistrySettings(ctx, store.RegistrySettings{Enabled: true, Domain: "registry.example.com"}); err != nil {
		t.Fatal(err)
	}
	logIn(client, owner.Email)

	client.PutJSON("/storage/object-store", map[string]any{"enabled": true, "domain": "nope"}).
		AssertInvalidMessage("domain", "domain must be a hostname of its own like s3.example.com")
	client.PutJSON("/storage/object-store", map[string]any{"enabled": true, "domain": "panel.example.com"}).
		AssertInvalidMessage("domain", "this hostname is used by the panel or the registry; the storage needs one of its own")
	client.PutJSON("/storage/object-store", map[string]any{"enabled": true, "domain": "registry.example.com"}).
		AssertInvalidMessage("domain", "this hostname is used by the panel or the registry; the storage needs one of its own")
	client.PutJSON("/storage/object-store", map[string]any{"enabled": true, "domain": "shop.example.com"}).
		AssertInvalidMessage("domain", "this hostname is already used by an app")
	client.PutJSON("/storage/object-store", map[string]any{"enabled": true, "domain": "s3.example.com", "tls_mode": "nope"}).
		AssertInvalidMessage("tls_mode", `tls_mode must be "auto" or "http_only"`)
}

func TestS3ConnectionRefusesWithTheOriginalMessages(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	logIn(client, owner.Email)

	valid := func(change map[string]any) map[string]any {
		body := map[string]any{"name": "r2", "endpoint": "r2.example.com", "region": "auto", "bucket": "backups", "access_key": "ak", "secret_key": "sk"}
		for k, v := range change {
			body[k] = v
		}
		return body
	}
	cases := []struct {
		name    string
		change  map[string]any
		field   string
		message string
	}{
		{"endpoint", map[string]any{"endpoint": "r2.example.com/path"}, "endpoint", "endpoint must be a host like s3.amazonaws.com or minio.example.com:9000"},
		{"bucket", map[string]any{"bucket": "Bad_Bucket"}, "bucket", "bucket must be a valid bucket name (3–63 lowercase letters, digits, dots and dashes)"},
		{"region", map[string]any{"region": "US East"}, "region", "region must be like us-east-1, or empty"},
		{"prefix", map[string]any{"prefix": "a/../b"}, "prefix", "prefix must be a folder path like backups/panel, or empty"},
		{"access key", map[string]any{"access_key": " "}, "access_key", "access_key is required"},
		{"secret key", map[string]any{"secret_key": ""}, "secret_key", "secret_key is required"},
		{"name", map[string]any{"name": string(make([]byte, 65))}, "name", "name must be at most 64 characters"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			client.PostJSON("/storage/connections", valid(c.change)).AssertInvalidMessage(c.field, c.message)
		})
	}

	stubS3Check(t, nil)
	client.WithoutRedirects().PostJSON("/storage/connections", valid(map[string]any{"name": "", "endpoint": "http://Minio.Example.com:9000/", "prefix": "/backups/panel/", "use_ssl": true})).AssertStatus(302)
	conns, err := services.Store(client.Context()).ListS3Connections(client.Context())
	if err != nil || len(conns) != 1 {
		t.Fatalf("unexpected connections: %+v (%v)", conns, err)
	}
	if c := conns[0]; c.Name != "backups" || c.Endpoint != "minio.example.com:9000" || c.UseSSL || c.Prefix != "backups/panel" {
		t.Fatalf("connection not normalised: %+v", c)
	}
}
