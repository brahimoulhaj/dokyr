package feature_test

import (
	"net/url"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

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

func TestOverviewReadsStoredHostHistory(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User.State(factories.Maintainer))
	now := time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)
	client.TravelTo(now)
	if err := services.Store(client.Context()).AddMetricSamples(client.Context(), now.Add(-time.Minute).Unix(), []store.MetricSample{
		{Kind: store.MetricHost, ResourceID: store.MetricHost, Memory: 1024},
	}); err != nil {
		t.Fatal(err)
	}

	client.ActingAs(&user).GetJSON("/overview/metrics/history").
		AssertOK().AssertHeader("Cache-Control", "no-store").
		AssertJSONPath("range", "1h").AssertJSONPath("points.0.memory", 1024)
	client.ActingAs(&user).GetJSON("/overview/metrics/history?range=invalid").AssertStatus(400)
}

func TestOverviewHostMetricsArePrivateOnMultiTenantPanels(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"DOKYR_MULTI_TENANT": "1"}))
	owner := client.Create(factories.User)
	platformAdmin := client.Create(factories.User.State(factories.PlatformAdmin))

	client.GetJSON("/overview/metrics/history").AssertUnauthorized()
	client.ActingAs(&owner).Get("/").AssertInertia("Dashboard").AssertProp("host_metrics_visible", false)
	for _, kind := range []string{"host", "docker", "history"} {
		client.ActingAs(&owner).GetJSON("/overview/metrics/" + kind).AssertForbidden()
	}
	client.ActingAs(&platformAdmin).GetJSON("/overview/metrics/history").AssertOK()
}
