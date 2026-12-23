package mcpapi

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"app/internal/store"
)

// migratedDB is an empty database with every migration applied. Running them for each test
// took a large part of the suite's time, so they run once and each test gets a copy.
var migratedDB = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "dokyr-api-test")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "template.db")
	st, err := store.Open(path, "")
	if err != nil {
		return nil, err
	}
	_, err = st.Migrate(context.Background())
	// Closing the last connection moves the WAL into the file, which is then complete.
	if closeErr := st.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return nil, err
	}
	return os.ReadFile(path)
})

// openStore opens a migrated database of its own for the test, and closes it at the end.
func openStore(t *testing.T) *store.Store {
	t.Helper()
	db, err := migratedDB()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "test.db")
	if err := os.WriteFile(path, db, 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(path, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	// Nothing is left to apply: the copy is a complete, current database.
	if applied, err := st.Migrate(context.Background()); err != nil || len(applied) != 0 {
		t.Fatalf("the copied database applied %v, %v", applied, err)
	}
	return st
}
