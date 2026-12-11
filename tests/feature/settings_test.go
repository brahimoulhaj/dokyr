package feature_test

import (
	"testing"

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
