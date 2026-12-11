package feature_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/database/factories"
	"app/services"
	"app/tests"
)

func TestSearchReturnsTeamScopedResourcesAndValidatesLength(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	st := services.Store(client.Context())

	if _, err := st.CreateProject(client.Context(), "billing-api", "Stripe integration"); err != nil {
		t.Fatal(err)
	}
	other, err := st.CreateOrganization(client.Context(), "Acme", "acme", user.ID)
	if err != nil {
		t.Fatal(err)
	}

	client.Get("/search?q=billing").AssertRedirect("/login")

	logIn(client, user.Email)

	res := client.GetJSON("/search?q=billing").AssertOK()
	var payload struct {
		Items []struct {
			Kind string `json:"kind"`
			Name string `json:"name"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(res.Body), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Items) != 1 || payload.Items[0].Name != "billing-api" {
		t.Fatalf("unexpected search results: %+v", payload.Items)
	}

	// Switching to another org hides the first org's projects.
	client.Put("/org", url.Values{"org_id": {other.ID}}).AssertRedirect("/")
	otherRes := client.GetJSON("/search?q=billing").AssertOK()
	if err := json.Unmarshal([]byte(otherRes.Body), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Items) != 0 {
		t.Fatalf("expected 0 results in other org, got %+v", payload.Items)
	}

	// Overlong query is rejected.
	client.GetJSON("/search?q=" + strings.Repeat("a", 257)).AssertStatus(http.StatusBadRequest)
}
