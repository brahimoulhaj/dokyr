package feature_test

import (
	"strings"
	"testing"
	"time"

	"app/internal/auth"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/database/factories"
	"app/internal/store"
	"app/services"
	"app/tests"
)

func TestSettingsTabsAndPermissions(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	admin := client.Create(factories.User.State(factories.Admin))
	maintainer := client.Create(factories.User.State(factories.Maintainer))

	client.Get("/settings").AssertRedirect("/login")
	client.ActingAs(&maintainer).Get("/settings").AssertOK().AssertInertia("Settings")

	// General settings update: admin/owner only.
	client.ActingAs(&maintainer).PatchJSON("/settings/general", map[string]any{
		"panel_domain": "blocked.test",
		"acme_email":   "a@b.test",
		"update_auto":  true,
	}).AssertForbidden()

	client.ActingAs(&admin).PatchJSON("/settings/general", map[string]any{
		"panel_domain": "panel.example.test",
		"acme_email":   "ops@example.test",
		"update_auto":  true,
	}).AssertRedirect("/settings?tab=general")

	st := services.Store(client.Context())
	if domain, _, err := st.GetSetting(client.Context(), store.SettingPanelDomain); err != nil || domain != "panel.example.test" {
		t.Fatalf("panel_domain = %q, %v", domain, err)
	}

	// Build limits update: admin/owner only.
	client.ActingAs(&maintainer).PatchJSON("/settings/builds", map[string]any{
		"cpus":       2,
		"memory_mb":  1024,
		"concurrent": 2,
	}).AssertForbidden()

	client.ActingAs(&admin).PatchJSON("/settings/builds", map[string]any{
		"cpus":       2,
		"memory_mb":  2048,
		"concurrent": 3,
	}).AssertRedirect("/settings?tab=builds")

	limits, err := st.GetBuildLimits(client.Context(), store.BuildLimits{Concurrent: 1})
	if err != nil || limits.Concurrent != 3 || limits.MemoryMB != 2048 {
		t.Fatalf("unexpected build limits: %+v, %v", limits, err)
	}

	// Inviting users: owner only.
	client.ActingAs(&admin).PostJSON("/settings/users/invite", map[string]any{
		"email": "new@example.test",
		"role":  "maintainer",
	}).AssertForbidden()

	client.ActingAs(&owner).PostJSON("/settings/users/invite", map[string]any{
		"email": "new@example.test",
		"role":  "maintainer",
	}).AssertRedirect("/settings?tab=users")

	invites, err := st.ListInvites(client.Context())
	if err != nil || len(invites) != 1 || invites[0].Email != "new@example.test" {
		t.Fatalf("unexpected invites: %+v, %v", invites, err)
	}

	// Creating an organization: admin/owner only.
	client.ActingAs(&maintainer).PostJSON("/settings/orgs", map[string]any{
		"name": "Blocked Team",
		"slug": "blocked-team",
	}).AssertForbidden()

	client.ActingAs(&owner).PostJSON("/settings/orgs", map[string]any{
		"name": "Platform",
		"slug": "platform",
	}).AssertRedirect("/settings?tab=teams")
}

func TestTeamSlugFromName(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	logIn(client, owner.Email)
	long := strings.Repeat("a", 40)
	for _, tc := range []struct{ name, slug string }{
		{"Café Studio!", "cafe-studio"},
		{"Cafe Studio", "cafe-studio-2"},
		{long + " one", long},
		{long + " two", long[:38] + "-2"},
		{"🌱", "team"},
	} {
		client.WithoutRedirects().PostJSON("/settings/orgs", map[string]string{"name": tc.name}).AssertRedirect("/settings?tab=teams")
		orgs, err := services.Store(client.Context()).UserOrganizations(client.Context(), owner.ID)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, org := range orgs {
			if org.Name == tc.name && org.Slug == tc.slug {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected %q to have slug %q", tc.name, tc.slug)
		}
	}
}

func TestSettingsPanelData(t *testing.T) {
	c := tests.New(t)
	owner := c.Create(factories.User)
	logIn(c, owner.Email)
	for _, path := range []string{"auth/me", "settings/panel", "auth/security", "auth/sessions", "users", "invites", "orgs", "settings/builds", "s3-connections", "notifications/kinds", "alert-rules", "notification-channels", "host/terminal/settings", "projects", "databases"} {
		t.Log(path)
		c.GetJSON("/settings/data/" + path).AssertOK()
	}
	c.PutJSON("/settings/data/settings/builds", map[string]any{"cpus": 1, "memory_mb": 1024, "concurrent": 1}).AssertOK()
	c.PostJSON("/settings/data/orgs", map[string]any{"name": "My Test Team"}).AssertCreated().AssertJSONPath("slug", "my-test-team")
	c.PostJSON("/settings/data/invites", map[string]any{"email": "invited@example.com", "role": "maintainer"}).AssertCreated()
	invites, err := services.Store(c.Context()).ListInvites(c.Context())
	if err != nil || len(invites) != 1 {
		t.Fatalf("invites: %d, %v", len(invites), err)
	}
	c.DeleteJSON("/settings/data/invites/" + invites[0].ID).AssertStatus(204)
	member := c.Create(factories.User.State(factories.Maintainer))
	c.ActingAs(&member).GetJSON("/settings/data/users").AssertForbidden()
	c.ActingAs(&member).PutJSON("/settings/data/settings/builds", map[string]any{"cpus": 1}).AssertForbidden()
}

func TestSettingsDeviceRevocation(t *testing.T) {
	c := tests.New(t, laraveltest.Env(map[string]string{"SESSION_DRIVER": "database", "SESSION_TABLE": "web_sessions"}))
	user := c.Create(factories.User)
	logIn(c, user.Email)
	ctx := c.Context()
	err := db.Table("web_sessions").Insert(ctx, db.Values{"id": "another-device", "user_id": user.ID, "last_activity": time.Now().Add(-time.Minute), "payload": "test"})
	if err != nil {
		t.Fatal(err)
	}
	const path = "/settings/data/auth/sessions"
	id := auth.HashToken("another-device")
	c.GetJSON(path).AssertOK().AssertJSONPath("0.current", true).AssertJSONPath("1.id", id)
	c.DeleteJSON(path+"/"+id, map[string]string{"password": "incorrect"}).AssertForbidden()
	c.DeleteJSON(path+"/"+id, map[string]string{"password": "password"}).AssertOK()
	c.GetJSON(path).AssertOK().AssertJSONPath("0.current", true)
	count, err := db.Table("web_sessions").Where("user_id", "=", user.ID).Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("remaining sessions: %d, %v", count, err)
	}
}
