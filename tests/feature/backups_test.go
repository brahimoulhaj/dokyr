package feature_test

import (
	"testing"

	"app/database/factories"
	"app/internal/store"
	"app/services"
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

func TestPanelBackupSetupAndAccess(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	admin := client.Create(factories.User.State(factories.Admin))
	maintainer := client.Create(factories.User.State(factories.Maintainer))
	logIn(client, owner.Email)
	ctx := client.Context()
	conn, err := services.Store(ctx).CreateS3Connection(ctx, store.S3Input{S3Connection: store.S3Connection{Name: "Built-in storage", Bucket: "panel", Endpoint: "127.0.0.1:9006"}})
	if err != nil {
		t.Fatal(err)
	}
	client.Get("/backups").AssertProp("connections.0.name", "Built-in storage").AssertProp("connections.0.bucket", "panel").AssertProp("backup.configured", false).AssertProp("backup.schedule", "0 3 * * *")
	body := map[string]any{"schedule": "0 3 * * *", "keep": 14, "s3_connection_id": conn.ID}
	client.PutJSON("/backups", body).AssertInvalidMessage("passphrase", "Use a passphrase of at least 12 characters.")
	body["keep"] = 0
	client.PutJSON("/backups", body).AssertInvalidMessage("keep", "Keep between 1 and 365 backups.")
	client.ActingAs(&maintainer).PutJSON("/backups", body).AssertForbidden()
	client.ActingAs(&maintainer).PostJSON("/backups/run", body).AssertForbidden()
	client.ActingAs(&admin).PostJSON("/backups/files/example/restore", body).AssertForbidden()
}
