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

func TestProjectShowUpdateAndRoleCheckedDelete(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	maintainer := client.Create(factories.User.State(factories.Maintainer))
	st := services.Store(client.Context())

	proj, err := st.CreateProject(client.Context(), "core", "Core apps")
	if err != nil {
		t.Fatal(err)
	}

	logIn(client, owner.Email)

	client.Get("/projects/"+proj.ID).
		AssertOK().
		AssertInertia("projects/Show").
		AssertProp("project.name", "core").
		AssertProp("tab", "apps")

	client.Patch("/projects/"+proj.ID, url.Values{
		"name":        {"core-v2"},
		"description": {"Updated"},
	}).AssertRedirect("/projects/" + proj.ID + "?tab=settings")

	client.Get("/projects/"+proj.ID+"?tab=settings").
		AssertOK().
		AssertProp("project.name", "core-v2").
		AssertProp("tab", "settings")

	// Maintainers cannot DELETE (blanket rule in teams.allowed).
	client.ActingAs(&maintainer).Delete("/projects/" + proj.ID).AssertForbidden()

	// Owners can DELETE an empty project.
	client.Delete("/projects/" + proj.ID).AssertRedirect("/projects")
	client.Get("/projects/" + proj.ID).AssertNotFound()
}

func TestProjectRouting(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	ctx := client.Context()
	st := services.Store(ctx)
	p, err := st.CreateProject(ctx, "shop", "")
	if err != nil {
		t.Fatal(err)
	}
	app, err := st.CreateApp(ctx, p.ID, store.AppInput{Name: "web", Image: "nginx:alpine", Port: 80})
	if err != nil {
		t.Fatal(err)
	}
	base := "/projects/" + p.ID
	tab := base + "?tab=routing"
	input := map[string]any{"hostname": "shop.example.test/api", "app_id": app.ID, "strip_prefix": true}
	client.ActingAs(&user).PostJSON(base+"/routes", input).AssertRedirect(tab)
	client.ActingAs(&user).Get(tab).AssertOK().AssertProp("routes.0.host_count", 1).AssertProp("routes.0.path", "/api")
	host := base + "/route-hosts/shop.example.test"
	client.ActingAs(&user).PatchJSON(host, map[string]any{"tls_mode": store.TLSHTTPOnly}).AssertRedirect(tab)
	rs, err := st.AppRoutes(ctx, app.ID)
	if err != nil || len(rs) != 1 || rs[0].TLSMode != store.TLSHTTPOnly || !rs[0].StripPrefix {
		t.Fatalf("routes: %+v, %v", rs, err)
	}
	input["hostname"] = "shop.example.test/v2"
	client.ActingAs(&user).PatchJSON(base+"/routes/"+rs[0].ID, input).AssertRedirect(tab)
	client.ActingAs(&user).Get(tab).AssertProp("routes.0.path", "/v2")
	client.ActingAs(&user).Delete(host).AssertRedirect(tab)
	client.ActingAs(&user).Get(tab).AssertProp("routes", []any{})
}

func TestProjectEnvironment(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	st := services.Store(client.Context())
	p, err := st.CreateProject(client.Context(), "shared", "")
	if err != nil {
		t.Fatal(err)
	}
	base := "/projects/" + p.ID
	tab := base + "?tab=environment"
	input := map[string]any{"environment": map[string]string{"SERVICE": "demo", "REGION": "west"}, "environment_order": []string{"# shared", "SERVICE", "REGION"}, "inherit": true}
	client.ActingAs(&user).PutJSON(base+"/environment", input).AssertRedirect(tab)
	client.ActingAs(&user).Get(tab).AssertOK().AssertProp("environment.inherit", true).AssertProp("environment.values.SERVICE", "demo").AssertProp("environment.order.0", "# shared").AssertProp("environment.order.1", "SERVICE")
	client.ActingAs(&user).Get(base).AssertProp("environment", nil)
	input["environment"] = map[string]string{"bad key": "oops"}
	client.ActingAs(&user).PutJSON(base+"/environment", input).AssertInvalid("environment")
	client.ActingAs(&user).Get(tab).AssertProp("environment.values.SERVICE", "demo")
	input["environment"] = map[string]string{}
	input["inherit"] = false
	client.ActingAs(&user).PutJSON(base+"/environment", input).AssertRedirect(tab)
	client.ActingAs(&user).Get(tab).AssertProp("environment.inherit", false)
}

func TestProjectSelectedApps(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	ctx := client.Context()
	st := services.Store(ctx)
	p, err := st.CreateProject(ctx, "bulk", "")
	if err != nil {
		t.Fatal(err)
	}
	app, err := st.CreateApp(ctx, p.ID, store.AppInput{Name: "web", Image: "nginx:alpine", Port: 80})
	if err != nil {
		t.Fatal(err)
	}
	base := "/projects/" + p.ID + "/apps"
	client.ActingAs(&user).PostJSON(base+"/"+app.ID+"/deploy?bulk=1", nil).AssertOK()
	input := map[string]any{"ids": []string{app.ID}, "password": "wrong"}
	client.ActingAs(&user).DeleteJSON(base, input).AssertInvalid("password")
	input["password"] = "password"
	input["ids"] = []string{app.ID, "missing"}
	client.ActingAs(&user).DeleteJSON(base, input).AssertNotFound()
	input["ids"] = []string{app.ID}
	client.ActingAs(&user).DeleteJSON(base, input).AssertOK()
	apps, err := st.ListApps(ctx, p.ID)
	if err != nil || len(apps) != 0 {
		t.Fatalf("apps after deletion: %d, %v", len(apps), err)
	}
}
