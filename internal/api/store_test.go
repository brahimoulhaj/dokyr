package api

import (
	"testing"

	"panel/internal/store"
	"panel/internal/store/storetest"
)

// openStore opens a migrated database of its own for the test, and closes it at the end.
func openStore(t *testing.T) *store.Store {
	t.Helper()
	return storetest.Open(t)
}
