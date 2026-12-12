package feature_test

import (
	"testing"

	"app/database/factories"
	"app/tests"
)

// The tests run without Docker, so the built-in storage is not available: its JSON
// endpoints answer 503 rather than failing, and the page still renders.
func TestObjectStoreEndpointsAnswerWhenTheStorageIsNotAvailable(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	logIn(client, owner.Email)

	client.GetJSON("/storage/buckets").AssertStatus(503)
	client.PostJSON("/storage/buckets", map[string]any{"name": "assets"}).AssertStatus(503)
	client.GetJSON("/storage/keys").AssertStatus(503)
	client.PostJSON("/storage/keys", map[string]any{"name": "web", "bucket": "assets", "permission": "read"}).AssertStatus(503)
	client.Delete("/storage/keys/missing").AssertStatus(503)
	client.Delete("/storage/buckets/assets").AssertStatus(503)
}
