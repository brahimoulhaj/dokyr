package feature_test

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	"app/database/factories"
	"app/internal/store"
	"app/services"
	"app/tests"
	"go.laravel.com/webtest"
)

func TestSettingsRefuseWithTheOriginalMessages(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	ctx := client.Context()
	st := services.Store(ctx)
	proj, _ := st.CreateProject(ctx, "shop", "")
	app, err := st.CreateApp(ctx, proj.ID, store.AppInput{Name: "web", SourceType: store.SourceImage, Image: "nginx", Port: 80})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateRoute(ctx, store.RouteInput{Hostname: "taken.example.com", AppID: app.ID}); err != nil {
		t.Fatal(err)
	}
	logIn(client, owner.Email)

	general := func(domain, email string) *webtest.Response {
		return client.PatchJSON("/settings/general", map[string]any{"panel_domain": domain, "acme_email": email})
	}
	general("not a host", "").AssertInvalidMessage("panel_domain", "domain must be a hostname like panel.example.com")
	general("panel.example.com", "nope").AssertInvalidMessage("acme_email", "acme_email must be an email address")
	general("taken.example.com", "").AssertInvalidMessage("panel_domain", "this hostname is already used by an app")

	cores := runtime.NumCPU()
	builds := func(cpus float64, memory int64, concurrent int) *webtest.Response {
		return client.PatchJSON("/settings/builds", map[string]any{"cpus": cpus, "memory_mb": memory, "concurrent": concurrent})
	}
	builds(1, 0, 17).AssertInvalidMessage("concurrent", "concurrent must be between 1 and 16")
	builds(float64(cores+1), 0, 1).AssertInvalidMessage("cpus", fmt.Sprintf("cpus must be between 0 (no cap) and %d, the cores of this server", cores))
	builds(0.05, 0, 1).AssertInvalidMessage("cpus", "cpus must be at least 0.1, or 0 for no cap")
	builds(0, 100, 1).AssertInvalidMessage("memory_mb", "memory_mb must be 0 (no cap) or at least 256")

	client.PostJSON("/settings/orgs", map[string]any{"name": strings.Repeat("a", 81), "slug": "ok"}).
		AssertInvalidMessage("name", "the name must have 1 to 80 characters")
	client.PostJSON("/settings/orgs", map[string]any{"name": "Acme", "slug": "Not A Slug"}).
		AssertInvalidMessage("slug", "the slug must be 1 to 40 lower case letters, digits and hyphens")
	client.WithoutRedirects().PostJSON("/settings/orgs", map[string]any{"name": "Acme Inc"}).AssertStatus(302)
	client.PostJSON("/settings/orgs", map[string]any{"name": "Other", "slug": "acme-inc"}).
		AssertInvalidMessage("slug", "a team already uses this slug")

	client.PostJSON("/settings/users/invite", map[string]any{"email": "nope", "role": "admin"}).
		AssertInvalidMessage("email", "enter a valid email address")
	client.PostJSON("/settings/users/invite", map[string]any{"email": "a@example.com", "role": "owner"}).
		AssertInvalidMessage("role", "choose the admin or maintainer role")

	client.PostJSON("/settings/notifications/channels", map[string]any{"name": "", "kind": "webhook", "url": "https://example.com/hook"}).
		AssertInvalidMessage("name", "enter a name of at most 64 characters")
	client.PostJSON("/settings/notifications/channels", map[string]any{"name": "ops", "kind": "webhook", "url": "ftp://x"}).
		AssertInvalidMessage("url", "enter a full http(s) URL")
	client.WithoutRedirects().PostJSON("/settings/notifications/channels", map[string]any{"name": "ops", "kind": "slack", "url": "https://hooks.slack.com/x"}).AssertStatus(302)
	client.PostJSON("/settings/notifications/channels", map[string]any{"name": "ops", "kind": "webhook", "url": "https://example.com/hook"}).
		AssertInvalidMessage("name", "a channel with this name already exists")
}

func TestProjectsAndTokensRefuseWithTheOriginalMessages(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	ctx := client.Context()
	st := services.Store(ctx)
	proj, _ := st.CreateProject(ctx, "shop", "")
	logIn(client, owner.Email)

	client.PostJSON("/projects", map[string]any{"name": ""}).AssertInvalidMessage("name", "name must be 1 to 64 characters")
	client.PostJSON("/projects", map[string]any{"name": strings.Repeat("a", 65)}).AssertInvalidMessage("name", "name must be 1 to 64 characters")
	client.PostJSON("/projects", map[string]any{"name": "x", "description": strings.Repeat("d", 501)}).
		AssertInvalidMessage("description", "description must be at most 500 characters")
	client.PostJSON("/projects", map[string]any{"name": "shop"}).AssertInvalidMessage("name", "a project with this name already exists")

	env := func(vars map[string]string) *webtest.Response {
		return client.PutJSON("/projects/"+proj.ID+"/environment", map[string]any{"environment": vars, "inherit": true})
	}
	env(map[string]string{"1BAD": "x"}).AssertInvalidMessage("environment",
		"environment variable names must contain letters, digits or underscores and cannot start with a digit; values cannot contain NUL")
	big := map[string]string{"BIG": strings.Repeat("x", 129*1024)}
	env(big).AssertInvalidMessage("environment", "environment variables must total at most 128 KiB")

	client.PostJSON("/tokens", map[string]any{"name": "  "}).AssertInvalidMessage("name", "name is required, at most 64 characters")
	client.PostJSON("/tokens", map[string]any{"name": strings.Repeat("t", 65)}).AssertInvalidMessage("name", "name is required, at most 64 characters")
}

func TestCronJobsRefuseWithTheOriginalMessages(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User.State(factories.Admin))
	ctx := client.Context()
	st := services.Store(ctx)
	ac := client.ActingAs(&admin)
	job := map[string]any{"name": "x", "schedule": "0 3 * * *", "command": "echo hi", "user": "root"}

	ac.PostJSON("/cron", job).AssertInvalidMessage("command", "confirm your password to change or run cron jobs")
	ac.PostJSON("/host-terminal/unlock", map[string]string{"password": "password"}).AssertNoContent()

	ac.PostJSON("/cron", map[string]any{"schedule": "0 3 * * *", "command": "echo hi"}).
		AssertInvalidMessage("user", "choose the user this job runs as; type root to run it as root")
	ac.PostJSON("/cron", map[string]any{"schedule": "0 3 * * *", "command": " ", "user": "root"}).
		AssertInvalidMessage("command", "a script is required")

	if err := st.SetSetting(ctx, store.SettingHostTermOff, "true"); err != nil {
		t.Fatal(err)
	}
	ac.PostJSON("/cron", job).AssertInvalidMessage("command", "host access is switched off in Settings; cron jobs do not run")
}

func TestWebhookRefusalsCarryTheOriginalMessages(t *testing.T) {
	client := tests.New(t)
	client.PostJSON("/api/hooks/deploy/nope", map[string]any{}).AssertNotFound().
		AssertJSON(map[string]any{"message": "no app has this deploy webhook; it may have been turned off or replaced"})
}
