package feature_test

import (
	"net/url"
	"testing"

	"app/database/factories"
	"app/internal/store"
	"app/services"
	"app/tests"
)

func TestActivityFiltersByGroupOutcomeAndTeam(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	st := services.Store(client.Context())

	if err := st.AddEvent(client.Context(), store.Event{
		OrgID:      store.DefaultOrgID,
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     "project.create",
		TargetType: "project",
		TargetName: "billing",
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.AddEvent(client.Context(), store.Event{
		OrgID:      store.DefaultOrgID,
		Actor:      "system",
		Action:     "deployment.failed",
		TargetType: "deployment",
		TargetName: "api",
		Detail:     "exit 1",
	}); err != nil {
		t.Fatal(err)
	}
	other, err := st.CreateOrganization(client.Context(), "Acme", "acme", user.ID)
	if err != nil {
		t.Fatal(err)
	}

	client.Get("/activity").AssertRedirect("/login")

	logIn(client, user.Email)

	client.Get("/activity").
		AssertOK().
		AssertInertia("Activity").
		AssertProp("total", 2)

	client.Get("/activity?outcome=failures").
		AssertOK().
		AssertProp("total", 1).
		AssertProp("events.0.action", "deployment.failed")

	client.Get("/activity?group=projects&q=billing").
		AssertOK().
		AssertProp("total", 1).
		AssertProp("events.0.target_name", "billing")

	// Switching to another org hides the first org's events.
	client.Put("/org", url.Values{"org_id": {other.ID}}).AssertRedirect("/")
	client.Get("/activity").
		AssertOK().
		AssertProp("total", 0)
}
