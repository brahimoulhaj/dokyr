package feature_test

import (
	"net/url"
	"strings"
	"testing"

	"app/database/factories"
	"app/services"
	"app/tests"
)

func TestDatabasesListCreateShowAndRoleCheckedDelete(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	maintainer := client.Create(factories.User.State(factories.Maintainer))
	proj, err := services.Store(client.Context()).CreateProject(client.Context(), "shop", "")
	if err != nil {
		t.Fatal(err)
	}

	client.Get("/databases").AssertRedirect("/login")

	logIn(client, owner.Email)

	client.Get("/databases").
		AssertOK().
		AssertInertia("databases/Index").
		AssertProp("databases", []any{})

	res := client.WithoutRedirects().Post("/databases", url.Values{
		"name":          {"main-pg"},
		"engine":        {"postgres"},
		"version":       {"17"},
		"project_id":    {proj.ID},
		"database_name": {"app"},
		"username":      {"app"},
	})
	res.AssertStatus(302)
	loc := res.Header.Get("Location")
	if !strings.HasPrefix(loc, "http://example.com/databases/") && !strings.HasPrefix(loc, "/databases/") {
		t.Fatalf("unexpected redirect: %q", loc)
	}
	id := loc[strings.LastIndex(loc, "/")+1:]

	client.Get("/databases/"+id).
		AssertOK().
		AssertInertia("databases/Show").
		AssertProp("database.name", "main-pg").
		AssertProp("database.engine", "postgres")

	// Maintainers cannot delete databases.
	client.ActingAs(&maintainer).Delete("/databases/" + id).AssertForbidden()

	// Owners can delete databases.
	client.Delete("/databases/" + id).AssertRedirect("/databases")
	client.Get("/databases/" + id).AssertNotFound()
}
