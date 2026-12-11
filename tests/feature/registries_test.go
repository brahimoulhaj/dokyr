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

	// Maintainers cannot delete registries.
	client.ActingAs(&maintainer).Delete("/registry/" + regs[0].ID).AssertForbidden()

	// Owners can delete registries.
	client.Delete("/registry/" + regs[0].ID).AssertRedirect("/registry")
}
