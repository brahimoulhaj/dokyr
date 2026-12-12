package feature_test

import (
	"net/url"
	"testing"

	"app/database/factories"
	"app/services"
	"app/tests"
)

func TestRegistryCRUDAndBuiltinPage(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	maintainer := client.Create(factories.User.State(factories.Maintainer))

	logIn(client, owner.Email)

	client.Get("/registry").AssertOK().AssertInertia("registry/Index")
	client.Get("/registry/builtin").AssertOK().AssertInertia("registry/Builtin")

	client.Post("/registry", url.Values{
		"name":     {"GHCR"},
		"server":   {"ghcr.io"},
		"username": {"octocat"},
		"password": {"ghp_secret"},
	}).AssertRedirect("/registry")

	regs, err := services.Store(client.Context()).ListRegistries(client.Context())
	if err != nil || len(regs) != 1 {
		t.Fatalf("expected 1 registry, got %d err=%v", len(regs), err)
	}

	client.Get("/registry").AssertProp("registries.0.Username", "octocat").AssertProp("registries.0.Server", "ghcr.io")

	// Maintainers cannot delete registries.
	client.ActingAs(&maintainer).Delete("/registry/" + regs[0].ID).AssertForbidden()

	// Owners can delete registries.
	client.Delete("/registry/" + regs[0].ID).AssertRedirect("/registry")
}

func TestRegistryManagementTabs(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	maintainer := client.Create(factories.User.State(factories.Maintainer))
	logIn(client, owner.Email)
	client.PutJSON("/registry/builtin?tab=settings", map[string]any{"domain": "registry.example.test", "enabled": true, "build_cache": true, "tls_mode": "http_only"}).AssertRedirect("/registry/builtin?tab=settings")
	client.Get("/registry").AssertProp("settings.build_cache", true).AssertProp("settings.domain", "registry.example.test")
	client.PostJSON("/registry/builtin/tokens?tab=settings", map[string]any{"name": "workflow", "scope": "pull"}).AssertRedirect("/registry/builtin?tab=settings")
	client.Get("/registry/builtin?tab=settings").AssertProp("tokens.0.Name", "workflow")
	client.Get("/registry/builtin?tab=settings").AssertProp("created_token", "")
	client.ActingAs(&maintainer).PostJSON("/registry/builtin/gc", map[string]any{}).AssertForbidden()
	client.ActingAs(&maintainer).Delete("/registry/builtin/images?repo=team/app&tag=v1").AssertForbidden()
}
