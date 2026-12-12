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
	detail, err := url.Parse(loc)
	if err != nil || detail.Query().Get("tab") != "" {
		t.Fatalf("expected to open the overview, got %q (%v)", loc, err)
	}
	id := detail.Path[strings.LastIndex(detail.Path, "/")+1:]

	client.Get("/databases/"+id).
		AssertOK().
		AssertInertia("databases/Show").
		AssertProp("database.name", "main-pg").
		AssertProp("database.engine", "postgres")

	for _, tab := range []string{"overview", "access", "connection", "backups", "logs", "metrics", "settings"} {
		client.Get(detail.Path+"?tab="+tab).AssertOK().AssertInertia("databases/Show").AssertProp("tab", tab).AssertProp("database.id", id).AssertProp("database_names.0", "app")
	}
	client.Get(detail.Path+"?tab=unknown").AssertProp("tab", "overview")
	client.PostJSON(detail.Path+"/stop?tab=logs", nil).AssertRedirect(detail.Path + "?tab=logs")
	client.Get(detail.Path+"?tab=logs").AssertProp("database.status", "stopped")
	client.GetJSON(detail.Path + "/metrics?range=1h").AssertOK()

	// Maintainers cannot delete databases.
	client.ActingAs(&maintainer).Delete("/databases/" + id).AssertForbidden()

	// Owners can delete databases.
	client.Delete("/databases/" + id).AssertRedirect("/databases")
	client.Get("/databases/" + id).AssertNotFound()
}
