package feature_test

import (
	"context"
	"errors"
	"testing"

	"app/database/factories"
	"app/handlers/storageview"
	"app/internal/store"
	"app/services"
	"app/tests"
)

// stubS3Check replaces the connection check; nil accepts every connection. It returns the
// connections the check was asked about.
func stubS3Check(t *testing.T, fail error) *[]store.S3Input {
	t.Helper()
	var seen []store.S3Input
	previous := storageview.CheckConnection
	storageview.CheckConnection = func(_ context.Context, in store.S3Input) error {
		seen = append(seen, in)
		return fail
	}
	lookup := storageview.LookupHost
	storageview.LookupHost = func(context.Context, string) ([]string, error) { return nil, errors.New("no such host") }
	t.Cleanup(func() { storageview.CheckConnection, storageview.LookupHost = previous, lookup })
	return &seen
}

func s3Body(change map[string]any) map[string]any {
	body := map[string]any{"name": "r2", "endpoint": "r2.example.com", "bucket": "backups", "access_key": "ak", "secret_key": "sk"}
	for k, v := range change {
		body[k] = v
	}
	return body
}

func TestStorageIndexPropsShowTheBuiltInStoreAndConnections(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	logIn(client, owner.Email)

	client.Get("/storage").AssertOK().
		AssertInertia("Storage").
		AssertProp("tab", "overview").
		AssertProp("object_store.enabled", false).
		AssertProp("object_store.state", "off").
		AssertProp("object_store.tls_mode", "auto")
	client.Get("/storage?tab=buckets").AssertProp("tab", "buckets")
	client.Get("/storage?tab=connections").AssertProp("tab", "connections")
	client.Get("/storage?tab=nope").AssertProp("tab", "overview")

	stubS3Check(t, nil)
	client.WithoutRedirects().PostJSON("/storage/connections", s3Body(nil)).AssertStatus(302)
	client.Get("/storage?tab=connections").AssertOK().
		AssertProp("connections.0.name", "r2").
		AssertProp("connections.0.endpoint", "r2.example.com").
		AssertProp("connections.0.use_ssl", true)
}

func TestS3ConnectionIsCheckedBeforeItIsSaved(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	logIn(client, owner.Email)

	seen := stubS3Check(t, errors.New("bucket \"backups\" does not exist"))
	client.PostJSON("/storage/connections", s3Body(nil)).
		AssertInvalidMessage("connection", `the connection check failed: bucket "backups" does not exist`)
	if len(*seen) != 1 || (*seen)[0].SecretKey != "sk" || (*seen)[0].Endpoint != "r2.example.com" {
		t.Fatalf("check saw %+v", *seen)
	}
	conns, err := services.Store(client.Context()).ListS3Connections(client.Context())
	if err != nil || len(conns) != 0 {
		t.Fatalf("a failed check must not save: %+v (%v)", conns, err)
	}

	// A refusal of the form comes before the check.
	client.PostJSON("/storage/connections", s3Body(map[string]any{"bucket": "X"})).
		AssertInvalidMessage("bucket", "bucket must be a valid bucket name (3–63 lowercase letters, digits, dots and dashes)")
	if len(*seen) != 1 {
		t.Fatalf("an invalid form reached the check: %+v", *seen)
	}
}

func TestMaintainerCannotAimAnS3ConnectionAtTheServersOwnNetwork(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User.State(factories.Admin))
	maintainer := client.Create(factories.User.State(factories.Maintainer))
	stubS3Check(t, nil)

	client.ActingAs(&maintainer).PostJSON("/storage/connections", s3Body(map[string]any{"endpoint": "10.0.0.5:9000"})).
		AssertInvalidMessage("endpoint", "10.0.0.5 is an address inside the server's own network; ask an admin to add it")
	client.ActingAs(&maintainer).PostJSON("/storage/connections", s3Body(map[string]any{"endpoint": "http://127.0.0.1:9000"})).
		AssertInvalidMessage("endpoint", "127.0.0.1 is an address inside the server's own network; ask an admin to add it")
	client.ActingAs(&admin).WithoutRedirects().PostJSON("/storage/connections", s3Body(map[string]any{"endpoint": "10.0.0.5:9000"})).
		AssertStatus(302)
}

func TestS3ConnectionTestRunsTheCheckAgain(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	logIn(client, owner.Email)
	stubS3Check(t, nil)
	client.WithoutRedirects().PostJSON("/storage/connections", s3Body(nil)).AssertStatus(302)
	conns, err := services.Store(client.Context()).ListS3Connections(client.Context())
	if err != nil || len(conns) != 1 {
		t.Fatalf("unexpected connections: %+v (%v)", conns, err)
	}

	client.PostJSON("/storage/connections/"+conns[0].ID+"/test", nil).AssertOK().AssertJSON(map[string]any{"ok": true})
	client.PostJSON("/storage/connections/missing/test", nil).AssertNotFound()

	stubS3Check(t, errors.New("access denied"))
	client.PostJSON("/storage/connections/"+conns[0].ID+"/test", nil).AssertStatus(502).
		AssertJSONPath("message", "the connection check failed: access denied")
}
