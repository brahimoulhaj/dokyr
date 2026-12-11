package feature_test

import (
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/broadcasttest"

	"app/database/factories"
	"app/events"
	"app/internal/store"
	"app/services"
	"app/tests"
)

func TestProjectsListAndCreation(t *testing.T) {
	client := tests.New(t)
	broadcasts := broadcasttest.New(client)
	user := client.Create(factories.User)

	client.Get("/projects").AssertRedirect("/login")

	logIn(client, user.Email)

	client.Get("/projects").
		AssertOK().
		AssertInertia("projects/Index").
		AssertProp("projects", []any{})

	// Creating a project validates name, creates it, broadcasts, and redirects to its page.
	client.Post("/projects", url.Values{"name": {""}}).AssertInvalid("name")

	res := client.WithoutRedirects().Post("/projects", url.Values{
		"name":        {"payments"},
		"description": {"Checkout services"},
	})
	res.AssertStatus(302)
	if loc := res.Header.Get("Location"); !strings.Contains(loc, "/projects/") {
		t.Fatalf("expected redirect to /projects/<id>, got %q", loc)
	}

	broadcasts.AssertBroadcasted(func(e events.ResourceChanged, _ broadcasttest.Broadcast) bool {
		return e.Resource == "projects" && e.OrgID == store.DefaultOrgID
	})

	// Duplicate project name in the same org is rejected.
	client.Post("/projects", url.Values{"name": {"payments"}}).AssertInvalid("name")

	client.Get("/projects").
		AssertOK().
		AssertProp("projects.0.name", "payments").
		AssertProp("projects.0.description", "Checkout services")

	// Suspended team cannot create projects.
	if err := services.Store(client.Context()).SetOrganizationStatus(client.Context(), store.DefaultOrgID, store.OrgSuspended); err != nil {
		t.Fatal(err)
	}
	client.Post("/projects", url.Values{"name": {"blocked"}}).AssertForbidden()
}
