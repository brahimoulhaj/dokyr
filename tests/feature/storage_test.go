package feature_test

import (
	"testing"

	"app/database/factories"
	"app/internal/store"
	"app/services"
	"app/tests"
)

func TestStoragePageShowsObjectStoreSettings(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	if err := services.Store(client.Context()).SetObjectStoreSettings(client.Context(), store.ObjectStoreSettings{Enabled: true}); err != nil {
		t.Fatal(err)
	}

	client.Get("/storage").AssertRedirect("/login")

	client.ActingAs(&user).Get("/storage").
		AssertOK().
		AssertInertia("Storage").
		AssertProp("object_store.enabled", true)
}
