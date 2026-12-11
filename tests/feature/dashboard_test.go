package feature_test

import (
	"net/url"
	"testing"

	"app/database/factories"
	"app/internal/store"
	"app/services"
	"app/tests"
)

func TestOverviewShowsTeamScopedProjectsDeploymentsAndRecentEvents(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	st := services.Store(client.Context())

	proj, err := st.CreateProject(client.Context(), "storefront", "Main shop")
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
	if _, err := st.CreateDeployment(client.Context(), app.ID, "manual", "nginx:alpine", 80, func(id string) string { return "/tmp/" + id + ".log" }); err != nil {
		t.Fatal(err)
	}
	if err := st.AddEvent(client.Context(), store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     "project.create",
		TargetType: "project",
		TargetID:   proj.ID,
		TargetName: proj.Name,
	}); err != nil {
		t.Fatal(err)
	}

	other, err := st.CreateOrganization(client.Context(), "Acme", "acme", user.ID)
	if err != nil {
		t.Fatal(err)
	}

	logIn(client, user.Email)

	client.Get("/").
		AssertOK().
		AssertInertia("Dashboard").
		AssertProp("projects.0.name", "storefront").
		AssertProp("projects.0.app_count", 1).
		AssertProp("active_deployments.0.app_name", "web").
		AssertProp("events.0.action", "project.create")

	// Switching to an empty org shows no projects or deployments from the default org.
	client.Put("/org", url.Values{"org_id": {other.ID}}).AssertRedirect("/")
	client.Get("/").
		AssertOK().
		AssertProp("projects", []any{}).
		AssertProp("active_deployments", []any{})
}
