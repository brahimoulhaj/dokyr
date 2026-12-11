package feature_test

import (
	"testing"

	"app/database/factories"
	"app/tests"
)

func TestBackupsRequiresAdminRole(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User.State(factories.Admin))
	maintainer := client.Create(factories.User.State(factories.Maintainer))

	client.Get("/backups").AssertRedirect("/login")
	client.ActingAs(&maintainer).Get("/backups").AssertForbidden()
	client.ActingAs(&admin).Get("/backups").AssertOK().AssertInertia("Backups")
}
