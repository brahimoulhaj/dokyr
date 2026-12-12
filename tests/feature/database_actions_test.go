package feature_test

import (
	"testing"

	"app/database/factories"
	"app/internal/store"
	"app/services"
	"app/tests"
)

func TestDatabaseLifecycleAndPublicAccess(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User.State(factories.Admin))
	maintainer := client.Create(factories.User.State(factories.Maintainer))
	st := services.Store(client.Context())

	proj, err := st.CreateProject(client.Context(), "db-proj", "")
	if err != nil {
		t.Fatal(err)
	}

	// Host a database via POST /databases.
	client.ActingAs(&maintainer).PostJSON("/databases", map[string]any{
		"name":          "main-pg",
		"engine":        "postgres",
		"version":       "17",
		"project_id":    proj.ID,
		"database_name": "app",
		"username":      "app",
	}).AssertOK().AssertInertia("databases/Show")

	dbs, err := st.ListDBInstances(client.Context())
	if err != nil || len(dbs) != 1 || dbs[0].Name != "main-pg" {
		t.Fatalf("unexpected databases: %+v (%v)", dbs, err)
	}
	dbID := dbs[0].ID

	// Connection details are revealed through a separate request.
	client.ActingAs(&maintainer).Get("/databases/"+dbID).
		AssertOK().
		AssertInertia("databases/Show").
		AssertProp("projects.0.name", "db-proj")
	client.ActingAs(&maintainer).GetJSON("/databases/"+dbID+"/connection").
		AssertOK().
		AssertJSONPath("PORT", "5432").
		AssertJSONPath("USERNAME", "app")

	// Stop and start database.
	client.ActingAs(&maintainer).PostJSON("/databases/"+dbID+"/stop", nil).AssertRedirect("/databases/" + dbID)
	stopped, _ := st.GetDBInstance(client.Context(), dbID)
	if stopped.DesiredState != "stopped" {
		t.Fatalf("expected stopped state, got %q", stopped.DesiredState)
	}
	client.ActingAs(&maintainer).PostJSON("/databases/"+dbID+"/start", nil).AssertRedirect("/databases/" + dbID)

	// Public access is admin-only.
	client.ActingAs(&maintainer).PutJSON("/databases/"+dbID+"/public", map[string]any{
		"port":  15432,
		"allow": "127.0.0.1/32",
	}).AssertForbidden()

	client.ActingAs(&admin).PutJSON("/databases/"+dbID+"/public", map[string]any{
		"port":  15432,
		"allow": "127.0.0.1/32",
	}).AssertRedirect("/databases/" + dbID + "?tab=settings")

	updated, _ := st.GetDBInstance(client.Context(), dbID)
	if updated.PublicPort != 15432 {
		t.Fatalf("expected public port 15432, got %d", updated.PublicPort)
	}

	// Backup trigger requires S3 destination.
	s3, err := st.CreateS3Connection(client.Context(), store.S3Input{
		Name:      "r2",
		Endpoint:  "r2.example.test",
		Bucket:    "backups",
		AccessKey: "ak",
		SecretKey: "sk",
	})
	if err != nil {
		t.Fatal(err)
	}
	client.ActingAs(&maintainer).PostJSON("/databases/"+dbID+"/backups", map[string]any{
		"s3_connection_id": s3.ID,
		"database_name":    "app",
	}).AssertRedirect("/databases/" + dbID + "?tab=backups")
}
