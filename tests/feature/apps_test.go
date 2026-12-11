package feature_test

import (
	"net/url"
	"strings"
	"testing"

	"app/database/factories"
	"app/internal/store"
	"app/internal/templates"
	"app/services"
	"app/tests"
)

func TestNewAppSupportsImageGitAndTemplates(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	st := services.Store(client.Context())

	proj, err := st.CreateProject(client.Context(), "shop", "")
	if err != nil {
		t.Fatal(err)
	}

	logIn(client, user.Email)

	client.Get("/projects/"+proj.ID+"/new").
		AssertOK().
		AssertInertia("apps/Create").
		AssertProp("project.name", "shop")

	// Image app.
	res := client.WithoutRedirects().Post("/projects/"+proj.ID+"/apps", url.Values{
		"name":        {"frontend"},
		"source_type": {"image"},
		"image":       {"nginx:alpine"},
		"port":        {"80"},
	})
	res.AssertStatus(302)
	if loc := res.Header.Get("Location"); !strings.Contains(loc, "/projects/"+proj.ID+"/apps/") {
		t.Fatalf("unexpected redirect: %q", loc)
	}

	// Duplicate app name is rejected.
	client.Post("/projects/"+proj.ID+"/apps", url.Values{
		"name":        {"frontend"},
		"source_type": {"image"},
		"image":       {"nginx:alpine"},
	}).AssertInvalid("name")

	// Git app.
	client.WithoutRedirects().Post("/projects/"+proj.ID+"/apps", url.Values{
		"name":        {"worker"},
		"source_type": {"git"},
		"git_repo":    {"https://github.com/example/worker"},
		"git_branch":  {"main"},
	}).AssertStatus(302)

	// Template app.
	firstTpl := templates.All()[0]
	client.WithoutRedirects().Post("/projects/"+proj.ID+"/apps", url.Values{
		"name":        {"tpl-app"},
		"source_type": {"template"},
		"template":    {firstTpl.ID},
	}).AssertStatus(302)
}

func TestAppShowUpdateAndRoleCheckedDelete(t *testing.T) {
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

	client.Get("/projects/"+proj.ID+"/apps/"+app.ID).
		AssertOK().
		AssertInertia("apps/Show").
		AssertProp("app.name", "web").
		AssertProp("tab", "deployments")

	client.Patch("/projects/"+proj.ID+"/apps/"+app.ID, url.Values{
		"name":  {"web-v2"},
		"image": {"nginx:1.27"},
		"port":  {"8080"},
	}).AssertRedirect("/projects/" + proj.ID + "/apps/" + app.ID + "?tab=settings")

	client.Get("/projects/"+proj.ID+"/apps/"+app.ID+"?tab=settings").
		AssertOK().
		AssertProp("app.name", "web-v2").
		AssertProp("app.port", 8080)

	// Maintainers cannot delete apps.
	client.ActingAs(&maintainer).Delete("/projects/" + proj.ID + "/apps/" + app.ID).AssertForbidden()

	// Owners can delete apps.
	client.Delete("/projects/" + proj.ID + "/apps/" + app.ID).AssertRedirect("/projects/" + proj.ID)
	client.Get("/projects/" + proj.ID + "/apps/" + app.ID).AssertNotFound()
}
