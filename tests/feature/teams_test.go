package feature_test

import (
	"net/url"
	"testing"

	"go.laravel.com/laraveltest"

	"app/database/factories"
	"app/internal/store"
	"app/services"
	"app/tests"
)

func TestPagesShowTheRoleInTheTeamNotTheUsersRow(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.Teamless)
	st := services.Store(client.Context())
	if err := st.AddMember(client.Context(), store.DefaultOrgID, user.ID, "maintainer"); err != nil {
		t.Fatal(err)
	}

	client.ActingAs(&user).Get("/").
		AssertOK().
		AssertProp("auth.user.role", "maintainer").
		AssertProp("auth.team.id", store.DefaultOrgID).
		AssertPropMissing("auth.user.password_hash")
}

func TestUsersWithoutATeamAreTurnedAway(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.Teamless)

	client.ActingAs(&user).Get("/").AssertForbidden()
}

func TestUsersWithoutATeamCanStillLogOut(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.Teamless)

	logIn(client, user.Email)
	client.Post("/logout", nil).AssertRedirect("/login").AssertGuest()
}

func TestPlatformAdminsActAsOwnersAnywhere(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.Teamless.State(factories.Maintainer, factories.PlatformAdmin))

	client.ActingAs(&user).Get("/").AssertOK().AssertProp("auth.user.role", "owner")
}

func TestMembersSwitchToAnotherTeam(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	other, err := services.Store(client.Context()).CreateOrganization(client.Context(), "Acme", "acme", user.ID)
	if err != nil {
		t.Fatal(err)
	}

	logIn(client, user.Email)
	client.Put("/org", url.Values{"org_id": {other.ID}}).AssertRedirect("/")

	client.Get("/").
		AssertProp("auth.team.name", "Acme").
		AssertProp("auth.orgs.1.name", "Acme")
}

func TestNobodySwitchesToATeamTheyAreNotIn(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	user := client.Create(factories.User)
	other, err := services.Store(client.Context()).CreateOrganization(client.Context(), "Acme", "acme", owner.ID)
	if err != nil {
		t.Fatal(err)
	}

	logIn(client, user.Email)
	client.Put("/org", url.Values{"org_id": {other.ID}}).AssertForbidden()
	client.Get("/").AssertProp("auth.team.id", store.DefaultOrgID)
}

func TestSuspendedTeamsCanOnlyBeViewed(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	if err := services.Store(client.Context()).SetOrganizationStatus(client.Context(), store.DefaultOrgID, store.OrgSuspended); err != nil {
		t.Fatal(err)
	}

	client.ActingAs(&user).Get("/").AssertOK().AssertProp("auth.team.suspended", true)
}

// logIn signs in through the form, so the session carries the user (and their team)
// across requests, which ActingAs does not.
func logIn(client *laraveltest.Client, email string) {
	client.Post("/login", url.Values{"email": {email}, "password": {"password"}}).AssertAuthenticated()
}
