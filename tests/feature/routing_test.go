package feature_test

import (
	"net/url"
	"testing"

	"app/database/factories"
	"app/internal/store"
	"app/services"
	"app/tests"
)

func TestRoutingCRUDAndDomainsRedirect(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	maintainer := client.Create(factories.User.State(factories.Maintainer))
	st := services.Store(client.Context())

	proj, err := st.CreateProject(client.Context(), "shop", "")
	if err != nil {
		t.Fatal(err)
	}
	app, err := st.CreateApp(client.Context(), proj.ID, store.AppInput{
		Name:  "web",
		Image: "nginx:alpine",
		Port:  80,
	})
	if err != nil {
		t.Fatal(err)
	}

	logIn(client, owner.Email)

	client.Get("/domains").AssertOK().AssertInertia("Routing")
	client.Get("/domains/example.com?tab=dns").AssertOK().AssertInertia("Routing").AssertProp("hostname", "example.com")
	client.Get("/routing").AssertRedirect("/domains")
	client.Get("/domains").
		AssertOK().
		AssertInertia("Routing").
		AssertProp("auth.server_owner", true).
		AssertProp("routes", []any{})

	client.Post("/routing", url.Values{
		"hostname": {"shop.example.com"},
		"path":     {"/"},
		"app_id":   {app.ID},
	}).AssertRedirect("/domains")

	routes, err := st.AllRoutes(client.Context())
	if err != nil || len(routes) != 1 {
		t.Fatalf("expected 1 route, got %d err=%v", len(routes), err)
	}

	// Maintainers cannot delete routes.
	client.ActingAs(&maintainer).Delete("/routing/" + routes[0].ID).AssertForbidden()

	// Owners can delete routes.
	client.Delete("/routing/" + routes[0].ID).AssertRedirect("/domains")
}
