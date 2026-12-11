package feature_test

import (
	"net/url"
	"testing"

	"app/database/factories"
	"app/services"
	"app/tests"
)

func TestGitConnectionsCRUDAndRoleCheck(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	maintainer := client.Create(factories.User.State(factories.Maintainer))

	logIn(client, owner.Email)

	client.Get("/git").AssertOK().AssertInertia("Git").AssertProp("connections", []any{})

	client.Post("/git", url.Values{
		"type":     {"token"},
		"name":     {"GitHub PAT"},
		"base_url": {"https://github.com"},
		"secret":   {"ghp_test"},
	}).AssertRedirect("/git")

	conns, err := services.Store(client.Context()).ListGitConnections(client.Context())
	if err != nil || len(conns) != 1 {
		t.Fatalf("expected 1 git connection, got %d err=%v", len(conns), err)
	}

	// Maintainers cannot delete Git connections.
	client.ActingAs(&maintainer).Delete("/git/" + conns[0].ID).AssertForbidden()

	// Owners can delete Git connections.
	client.Delete("/git/" + conns[0].ID).AssertRedirect("/git")
}
