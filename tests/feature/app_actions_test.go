package feature_test

import (
	"testing"

	"app/database/factories"
	"app/internal/store"
	"app/services"
	"app/tests"
)

func TestAppDetailDeployLifecycleEnvMountsHealthAndRoutes(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User.State(factories.Admin))
	maintainer := client.Create(factories.User.State(factories.Maintainer))
	st := services.Store(client.Context())

	proj, err := st.CreateProject(client.Context(), "demo", "")
	if err != nil {
		t.Fatal(err)
	}
	app, err := st.CreateApp(client.Context(), proj.ID, store.AppInput{
		Name:  "wordpress",
		Image: "wordpress:latest",
		Port:  80,
	})
	if err != nil {
		t.Fatal(err)
	}
	base := "/projects/" + proj.ID + "/apps/" + app.ID

	// Trigger deploy from the App Detail button.
	client.ActingAs(&maintainer).PostJSON(base+"/deploy", nil).AssertRedirect(base + "?tab=deployments")
	deps, err := st.ListDeployments(client.Context(), app.ID, 10)
	if err != nil || len(deps) != 1 || deps[0].Trigger != "manual" {
		t.Fatalf("unexpected deployments: %+v (%v)", deps, err)
	}

	// Stop & start app.
	client.ActingAs(&maintainer).PostJSON(base+"/stop", nil).AssertRedirect(base)
	stopped, _ := st.GetApp(client.Context(), app.ID)
	if stopped.DesiredState != store.StateStopped {
		t.Fatalf("expected stopped state, got %q", stopped.DesiredState)
	}
	client.ActingAs(&maintainer).PostJSON(base+"/start", nil).AssertRedirect(base)

	// Environment variables update.
	client.ActingAs(&maintainer).PutJSON(base+"/environment", map[string]any{
		"raw": "WORDPRESS_DB_HOST=db\nWORDPRESS_DB_NAME=wp\n",
	}).AssertRedirect(base + "?tab=settings")
	updated, _ := st.GetApp(client.Context(), app.ID)
	if updated.Environment["WORDPRESS_DB_HOST"] != "db" || updated.Environment["WORDPRESS_DB_NAME"] != "wp" {
		t.Fatalf("unexpected env: %+v", updated.Environment)
	}

	// Maintainer can add a Docker volume mount, but NOT a host bind mount.
	client.ActingAs(&maintainer).PutJSON(base+"/mounts", map[string]any{
		"mounts": []map[string]any{
			{"type": "bind", "source": "/etc", "target": "/host-etc"},
		},
	}).AssertForbidden()

	client.ActingAs(&admin).PutJSON(base+"/mounts", map[string]any{
		"mounts": []map[string]any{
			{"type": "volume", "source": "wp-data", "target": "/var/www/html"},
		},
	}).AssertRedirect(base + "?tab=settings")

	// Health check update.
	client.ActingAs(&maintainer).PutJSON(base+"/health", map[string]any{
		"type":         "http",
		"path":         "/wp-login.php",
		"interval":     5,
		"timeout":      3,
		"retries":      3,
		"start_period": 15,
		"drain":        10,
	}).AssertRedirect(base + "?tab=settings")
	hc, _, err := st.AppHealthCheck(client.Context(), app.ID)
	if err != nil || hc.Type != store.HealthHTTP || hc.Path != "/wp-login.php" {
		t.Fatalf("unexpected health check: %+v (%v)", hc, err)
	}

	// Add and delete a route.
	client.ActingAs(&admin).PostJSON(base+"/routes", map[string]any{
		"hostname": "wp.example.test",
		"path":     "/",
	}).AssertRedirect(base + "?tab=routing")
	routes, _ := st.AppRoutes(client.Context(), app.ID)
	if len(routes) != 1 || routes[0].Hostname != "wp.example.test" {
		t.Fatalf("unexpected routes: %+v", routes)
	}
	client.ActingAs(&admin).Delete(base + "/routes/" + routes[0].ID).AssertRedirect(base + "?tab=routing")

	// Enable and disable deploy webhook (maintainer allowed).
	client.ActingAs(&maintainer).PostJSON(base+"/deploy-hook", nil).AssertRedirect(base + "?tab=settings")
	client.ActingAs(&maintainer).Delete(base + "/deploy-hook").AssertRedirect(base + "?tab=settings")
}
