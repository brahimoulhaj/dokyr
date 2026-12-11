package feature_test

import (
	"testing"
	"time"

	"app/database/factories"
	"app/internal/store"
	"app/services"
	"app/tests"
)

func TestTokensSessionOnlyAndOwnerScoped(t *testing.T) {
	client := tests.New(t)
	maintainer := client.Create(factories.User.State(factories.Maintainer))
	other := client.Create(factories.User.State(factories.Admin))

	client.Get("/tokens").AssertRedirect("/login")

	// Requests carrying an Authorization header are rejected even with a session.
	client.ActingAs(&maintainer).
		WithHeader("Authorization", "Bearer dokyr_fake").
		Get("/tokens").
		AssertForbidden()

	// Maintainer can view, create, and revoke their own API token.
	client.ActingAs(&maintainer).Get("/tokens").AssertOK().AssertInertia("Tokens")

	client.ActingAs(&maintainer).PostJSON("/tokens", map[string]any{
		"name": "ci-deploy",
	}).AssertRedirect("/tokens")

	st := services.Store(client.Context())
	list, err := st.ListAPITokens(client.Context(), maintainer.ID)
	if err != nil {
		t.Fatalf("list tokens: %v", err)
	}
	if len(list) != 1 || list[0].Name != "ci-deploy" {
		t.Fatalf("unexpected tokens: %+v", list)
	}

	// Another user cannot revoke maintainer's token.
	client.ActingAs(&other).Delete("/tokens/" + list[0].ID).AssertNotFound()

	// Maintainer can revoke their own token.
	client.ActingAs(&maintainer).Delete("/tokens/" + list[0].ID).AssertRedirect("/tokens")

	remaining, err := st.ListAPITokens(client.Context(), maintainer.ID)
	if err != nil {
		t.Fatalf("list remaining tokens: %v", err)
	}
	if len(remaining) != 0 {
		t.Fatalf("expected 0 tokens, got %d", len(remaining))
	}
}

func TestTokensRevokeOAuthGrant(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User.State(factories.Maintainer))

	st := services.Store(client.Context())
	if _, err := st.SaveOAuthClient(client.Context(), store.OAuthClient{
		ID:           "client-1",
		Name:         "MCP Client",
		RedirectURIs: []string{"http://127.0.0.1/cb"},
	}); err != nil {
		t.Fatalf("save oauth client: %v", err)
	}
	grant, err := st.CreateOAuthGrant(client.Context(), "client-1", user.ID, store.OAuthScopeRead, "https://panel.test", store.OAuthTokens{
		AccessHash:       "acc-hash",
		AccessExpiresAt:  time.Now().Add(time.Hour),
		RefreshHash:      "ref-hash",
		RefreshExpiresAt: time.Now().Add(24 * time.Hour),
	})
	if err != nil {
		t.Fatalf("create oauth grant: %v", err)
	}

	client.ActingAs(&user).Delete("/tokens/grants/" + grant.ID).AssertRedirect("/tokens")

	grants, err := st.ListOAuthGrants(client.Context(), user.ID)
	if err != nil {
		t.Fatalf("list grants: %v", err)
	}
	if len(grants) != 0 {
		t.Fatalf("expected 0 grants, got %d", len(grants))
	}
}
