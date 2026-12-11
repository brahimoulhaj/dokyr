package feature_test

import (
	"net/url"
	"strings"
	"testing"

	"app/database/factories"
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

	client.Get("/projects/" + proj.ID + "/new").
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
