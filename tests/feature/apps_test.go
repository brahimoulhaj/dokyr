package feature_test

import (
	"context"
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
		"port":        {"80"},
	}).AssertInvalid("name")

	// Git app.
	client.WithoutRedirects().Post("/projects/"+proj.ID+"/apps", url.Values{
		"name":        {"worker"},
		"source_type": {"git"},
		"git_repo":    {"https://github.com/example/worker"},
		"git_branch":  {"main"},
		"port":        {"8080"},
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
		AssertProp("current_deployment", nil).
		AssertProp("latest_deployment", nil).
		AssertProp("tab", "overview")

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

func TestAppDetailsSettingsPreserveOtherFieldsAndHideSecrets(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	st := services.Store(client.Context())
	project, err := st.CreateProject(client.Context(), "detail", "")
	if err != nil {
		t.Fatal(err)
	}
	app, err := st.CreateApp(client.Context(), project.ID, store.AppInput{
		Name: "worker", Image: "alpine:3.22", Port: 8080, StartCommand: "start-worker",
		Environment: map[string]string{"APP_ENV": "local", "SMTP_PASSWORD": "hidden"},
		EnvMeta:     map[string]store.EnvVarMeta{"SMTP_PASSWORD": {Scope: store.EnvScopeRuntime, Secret: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	base := "/projects/" + project.ID + "/apps/" + app.ID

	client.ActingAs(&owner).PatchJSON(base+"?section=resources", map[string]any{"cpu_limit": 1.5, "memory_mb": 128}).
		AssertRedirect(base + "?section=resources&tab=settings")
	client.ActingAs(&owner).PatchJSON(base, map[string]any{"start_command": ""}).AssertRedirect(base + "?tab=settings")
	client.ActingAs(&owner).Get(base+"?tab=settings&section=environment").AssertOK().AssertInertia("apps/Show").
		AssertProp("app.name", "worker").
		AssertProp("app.port", 8080).
		AssertProp("app.start_command", "").
		AssertProp("app.cpu_limit", 1.5).
		AssertProp("environment", map[string]string{"APP_ENV": "local"}).
		AssertProp("environment_meta.SMTP_PASSWORD.secret", true)

	client.ActingAs(&owner).PutJSON(base+"/environment?section=environment", map[string]any{
		"environment":       map[string]string{"APP_ENV": "stage"},
		"environment_meta":  map[string]store.EnvVarMeta{"SMTP_PASSWORD": {Scope: store.EnvScopeRuntime, Secret: true}},
		"environment_order": []string{"# Settings", "APP_ENV", "SMTP_PASSWORD"},
	}).AssertRedirect(base + "?section=environment&tab=settings")
	saved, err := st.GetApp(client.Context(), app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Environment["SMTP_PASSWORD"] != "hidden" || saved.Environment["APP_ENV"] != "stage" {
		t.Fatal("saving a visible variable must preserve an existing secret")
	}
}

func TestAppDetailsCheckTeamAndParentResources(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	st := services.Store(client.Context())
	team, err := st.CreateOrganization(client.Context(), "Other", "other-app-team", owner.ID)
	if err != nil {
		t.Fatal(err)
	}

	makeApp := func(ctx context.Context, name string) store.App {
		t.Helper()
		p, err := st.CreateProject(ctx, name, "")
		if err != nil {
			t.Fatal(err)
		}
		a, err := st.CreateApp(ctx, p.ID, store.AppInput{Name: name, Image: "alpine:3.22", Port: 80})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	local := makeApp(client.Context(), "local-app")
	other := makeApp(store.WithOrg(client.Context(), team.ID), "other-app")
	outside := "/projects/" + other.ProjectID + "/apps/" + other.ID
	inside := "/projects/" + local.ProjectID + "/apps/" + local.ID
	dep, err := st.CreateDeployment(client.Context(), other.ID, "manual", "alpine:3.22", 80, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	route, err := st.CreateRoute(client.Context(), store.RouteInput{AppID: other.ID, Hostname: "outside.example.test", Path: "/"})
	if err != nil {
		t.Fatal(err)
	}

	client.ActingAs(&owner).Get(outside).AssertNotFound()
	client.ActingAs(&owner).GetJSON(outside + "/metrics").AssertNotFound()
	client.ActingAs(&owner).Get("/deployments/" + dep.ID + "/log/stream").AssertNotFound()
	client.ActingAs(&owner).GetJSON("/queue/deployments/" + dep.ID).AssertNotFound()
	client.ActingAs(&owner).PostJSON(inside+"/deployments/"+dep.ID+"/cancel", nil).AssertNotFound()
	client.ActingAs(&owner).Delete(inside + "/routes/" + route.ID).AssertNotFound()
	client.ActingAs(&owner).GetJSON(inside+"/metrics?range=6h").AssertOK().AssertJSONPath("range", "6h")
}

func TestQueueDeploymentCanBeViewedWhenRuntimeIsUnavailable(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	st := services.Store(client.Context())
	project, err := st.CreateProject(client.Context(), "queue", "")
	if err != nil {
		t.Fatal(err)
	}
	app, err := st.CreateApp(client.Context(), project.ID, store.AppInput{Name: "worker", Image: "nginx:alpine", Port: 80})
	if err != nil {
		t.Fatal(err)
	}
	base := "/projects/" + project.ID + "/apps/" + app.ID
	client.ActingAs(&owner).Post(base+"/deploy", nil).AssertRedirect(base + "?tab=deployments")
	deployments, err := st.ListDeployments(client.Context(), app.ID, 1)
	if err != nil || len(deployments) != 1 {
		t.Fatalf("expected one deployment, got %d: %v", len(deployments), err)
	}
	id := deployments[0].ID
	client.ActingAs(&owner).PostJSON(base+"/deployments/"+id+"/cancel", nil).AssertServiceUnavailable()
	client.ActingAs(&owner).GetJSON("/queue/deployments/"+id).
		AssertOK().
		AssertJSONPath("status", store.DeployQueued)
}

func TestAppSettingsKeepHostAccessAdminOnly(t *testing.T) {
	client := tests.New(t)
	maintainer := client.Create(factories.User.State(factories.Maintainer))
	st := services.Store(client.Context())
	project, err := st.CreateProject(client.Context(), "restricted-app-settings", "")
	if err != nil {
		t.Fatal(err)
	}
	app, err := st.CreateApp(client.Context(), project.ID, store.AppInput{
		Name: "web", SourceType: store.SourceGit, Port: 80,
		Git: store.GitSource{Repository: "https://github.com/example/web", Branch: "main"},
	})
	if err != nil {
		t.Fatal(err)
	}
	base := "/projects/" + project.ID + "/apps/" + app.ID

	client.ActingAs(&maintainer).PatchJSON(base+"?section=source", map[string]any{
		"builder": "buildpacks", "build_options": map[string]string{"image": "example/builder"},
	}).AssertForbidden()
	client.ActingAs(&maintainer).PutJSON(base+"/mounts", map[string]any{
		"mounts": []store.AppMount{{Type: "volume", Source: "dokyr-data", Target: "/data"}},
	}).AssertForbidden()
	client.ActingAs(&maintainer).PatchJSON(base+"?section=resources", map[string]any{"cpu_limit": 0.5}).
		AssertRedirect(base + "?section=resources&tab=settings")
}

func TestNewAppKeepsEnvironmentLimitsAndBuildSettings(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	st := services.Store(client.Context())
	proj, err := st.CreateProject(client.Context(), "shop", "")
	if err != nil {
		t.Fatal(err)
	}
	logIn(client, user.Email)

	client.WithoutRedirects().PostJSON("/projects/"+proj.ID+"/apps", map[string]any{
		"name":        "web",
		"source_type": "image",
		"image":       "nginx:alpine",
		"port":        80,
		"environment": map[string]string{"APP_ENV": "production"},
		"cpu_limit":   0.5,
		"memory_mb":   256,
	}).AssertStatus(302)

	client.WithoutRedirects().PostJSON("/projects/"+proj.ID+"/apps", map[string]any{
		"name":            "site",
		"source_type":     "git",
		"git_repo":        "https://github.com/example/site.git",
		"git_branch":      "main",
		"builder":         "static",
		"dockerfile_path": "Dockerfile",
		"build_options":   map[string]any{"output_dir": "dist", "spa": true},
		"port":            80,
	}).AssertStatus(302)

	apps, err := st.ListApps(client.Context(), proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]store.App{}
	for _, a := range apps {
		byName[a.Name] = a
	}
	web, site := byName["web"], byName["site"]
	if web.Environment["APP_ENV"] != "production" || web.CPULimit != 0.5 || web.MemoryMB != 256 {
		t.Fatalf("web = %+v", web)
	}
	if site.Git.Builder != "static" || site.Git.Options.OutputDir != "dist" || !site.Git.Options.SPA {
		t.Fatalf("site git = %+v", site.Git)
	}

	// A path outside the repository is refused.
	client.PostJSON("/projects/"+proj.ID+"/apps", map[string]any{
		"name":          "bad",
		"source_type":   "git",
		"git_repo":      "https://github.com/example/bad.git",
		"build_context": "../etc",
	}).AssertInvalid("build_context")
}

func TestImportComposeChecksThenCreates(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	st := services.Store(client.Context())
	proj, err := st.CreateProject(client.Context(), "stack", "")
	if err != nil {
		t.Fatal(err)
	}
	logIn(client, user.Email)

	file := "services:\n  web:\n    image: nginx:alpine\n    ports: [\"8080:80\"]\n  cache:\n    image: redis:7\n"
	client.PostJSON("/projects/"+proj.ID+"/compose", map[string]any{"compose": file, "dry_run": true}).
		AssertStatus(200)
	if apps, _ := st.ListApps(client.Context(), proj.ID); len(apps) != 0 {
		t.Fatalf("a dry run created %d apps", len(apps))
	}

	client.PostJSON("/projects/"+proj.ID+"/compose", map[string]any{"compose": file}).AssertStatus(201)
	if apps, _ := st.ListApps(client.Context(), proj.ID); len(apps) != 2 {
		t.Fatalf("apps = %d, want 2", len(apps))
	}

	client.PostJSON("/projects/"+proj.ID+"/compose", map[string]any{"compose": "services: ["}).AssertStatus(422)
}
