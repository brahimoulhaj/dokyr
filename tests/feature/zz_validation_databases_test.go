package feature_test

import (
	"net/url"
	"testing"

	"app/database/factories"
	"app/internal/store"
	"app/services"
	"app/tests"
)

func TestDatabaseRefusesWithTheOriginalMessages(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	st := services.Store(client.Context())
	proj, err := st.CreateProject(client.Context(), "shop", "")
	if err != nil {
		t.Fatal(err)
	}
	logIn(client, owner.Email)

	body := map[string]any{"name": "main-pg", "engine": "postgres", "version": "17", "project_id": proj.ID}
	client.WithoutRedirects().PostJSON("/databases", body).AssertStatus(302)
	client.PostJSON("/databases", body).
		AssertInvalidMessage("name", "a database instance with this name already exists in the project")

	list, err := st.ListDBInstances(client.Context())
	if err != nil || len(list) != 1 {
		t.Fatalf("unexpected instances: %+v (%v)", list, err)
	}
	path := "/databases/" + list[0].ID

	client.DeleteJSON(path, map[string]any{"name": "other"}).
		AssertInvalidMessage("operation", "confirm deletion with the instance name")
	client.PostJSON(path+"/catalog/database_create", map[string]any{"name": "x"}).
		AssertStatus(503)
	client.GetJSON(path + "/users/missing/connection?database_id=missing").AssertNotFound()
}

func TestGitConnectionUnavailableMessage(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	logIn(client, owner.Email)

	client.PostJSON("/git", map[string]any{"type": store.GitTypeDeployKey, "name": "ci"}).
		AssertInvalidMessage("name", "Git connections are not available on this panel")
	client.PostJSON("/git/github", map[string]any{}).
		AssertStatus(503)
}

func TestRegistryRefusesWithTheOriginalMessages(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	logIn(client, owner.Email)

	cases := []struct {
		name    string
		body    map[string]any
		field   string
		message string
	}{
		{"server with path", map[string]any{"server": "ghcr.io/org", "username": "u", "password": "p"},
			"server", "server must be a registry host like ghcr.io or registry.example.com:5000 (docker.io for Docker Hub)"},
		{"no username", map[string]any{"server": "ghcr.io", "password": "p"}, "username", "username is required"},
		{"no password", map[string]any{"server": "ghcr.io", "username": "u"}, "password", "password (or access token) is required"},
		{"long name", map[string]any{"name": string(make([]byte, 65)), "server": "ghcr.io", "username": "u", "password": "p"},
			"name", "name must be at most 64 characters"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			client.PostJSON("/registry", c.body).AssertInvalidMessage(c.field, c.message)
		})
	}

	// The name defaults to the server.
	client.Post("/registry", url.Values{"server": {"ghcr.io"}, "username": {"u"}, "password": {"p"}}).AssertRedirect("/registry")
	regs, err := services.Store(client.Context()).ListRegistries(client.Context())
	if err != nil || len(regs) != 1 || regs[0].Name != "ghcr.io" {
		t.Fatalf("unexpected registries: %+v (%v)", regs, err)
	}
}

func TestBuiltinRegistryRefusesWithTheOriginalMessages(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	logIn(client, owner.Email)
	if err := services.Store(client.Context()).SetSetting(client.Context(), store.SettingPanelDomain, "panel.example.test"); err != nil {
		t.Fatal(err)
	}

	client.PutJSON("/registry/builtin", map[string]any{"tls_mode": "weird"}).
		AssertInvalidMessage("tls_mode", `tls_mode must be "auto" or "http_only"`)
	client.PutJSON("/registry/builtin", map[string]any{"enabled": true, "domain": ""}).
		AssertInvalidMessage("domain", "domain must be a hostname of its own like registry.example.com")
	client.PutJSON("/registry/builtin", map[string]any{"domain": "registry"}).
		AssertInvalidMessage("domain", "domain must be a hostname of its own like registry.example.com")
	client.PutJSON("/registry/builtin", map[string]any{"enabled": true, "domain": "panel.example.test"}).
		AssertInvalidMessage("domain", "this hostname is the panel's own domain; the registry needs one of its own")
	client.PutJSON("/registry/builtin", map[string]any{"domain": "reg.example.test", "s3_connection_id": "missing"}).
		AssertInvalidMessage("s3_connection_id", "s3_connection_id is not an S3 connection of this panel")

	client.PostJSON("/registry/builtin/tokens", map[string]any{"name": "Bad Name", "scope": "push"}).
		AssertInvalidMessage("name", "name must be 1 to 64 lowercase letters, digits, dots, dashes or underscores; it is the docker login username")
	client.PostJSON("/registry/builtin/tokens", map[string]any{"name": "ci", "scope": "admin"}).
		AssertInvalidMessage("scope", `scope must be "pull" or "push"`)
	client.WithoutRedirects().PostJSON("/registry/builtin/tokens", map[string]any{"name": "ci", "scope": "pull"}).AssertStatus(302)
	client.PostJSON("/registry/builtin/tokens", map[string]any{"name": "ci", "scope": "pull"}).
		AssertInvalidMessage("name", "a registry token with this name exists")
}

func TestVolumeBackupUnavailableMessage(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	st := services.Store(client.Context())
	proj, err := st.CreateProject(client.Context(), "shop", "")
	if err != nil {
		t.Fatal(err)
	}
	app, err := st.CreateApp(client.Context(), proj.ID, store.AppInput{Name: "web", Image: "nginx:alpine", Port: 80})
	if err != nil {
		t.Fatal(err)
	}
	logIn(client, owner.Email)

	client.PostJSON("/projects/"+proj.ID+"/apps/"+app.ID+"/volume-backups", map[string]any{"volume": "data", "s3_connection_id": "x"}).
		AssertInvalidMessage("backup", "volume backups are not available")
}
