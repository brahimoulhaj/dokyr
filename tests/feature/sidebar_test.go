package feature_test

import (
	"fmt"
	"net/url"
	"testing"

	"app/database/factories"
	"app/internal/store"
	"app/services"
	"app/tests"
)

func TestSidebarSharesCountsAndRecentProjectsScopedToTheTeam(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	st := services.Store(client.Context())

	for i := range 6 {
		if _, err := st.CreateProject(client.Context(), fmt.Sprintf("proj-%d", i+1), ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.SetRegistrySettings(client.Context(), store.RegistrySettings{Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetObjectStoreSettings(client.Context(), store.ObjectStoreSettings{Enabled: true}); err != nil {
		t.Fatal(err)
	}

	other, err := st.CreateOrganization(client.Context(), "Acme", "acme", user.ID)
	if err != nil {
		t.Fatal(err)
	}

	logIn(client, user.Email)

	client.Get("/").
		AssertOK().
		AssertProp("sidebar.projects_count", 6).
		AssertProp("sidebar.registries_count", 1).
		AssertProp("sidebar.storage.enabled", true).
		AssertProp("sidebar.storage.state", "running")

	// Switching to an empty org updates the team-scoped project count to 0.
	client.Put("/org", url.Values{"org_id": {other.ID}}).AssertRedirect("/")
	client.Get("/").
		AssertOK().
		AssertProp("sidebar.projects_count", 0)
}
