package store

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
)

// The Laravel Go previews had remember_token as migration 59. Such a database must still
// get the release's 59 and everything after it.
func TestMigrateFromLaravelPreview(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "preview.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.migrate(ctx, 58); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`ALTER TABLE users ADD COLUMN remember_token TEXT`,
		`INSERT INTO schema_migrations (version, name, applied_at) VALUES (59, 'remember_token', '2026-01-01T00:00:00Z')`,
	} {
		if _, err := s.db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}

	applied, err := s.Migrate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(applied, 59) || !slices.Contains(applied, 69) {
		t.Fatalf("applied %v, want 59 to 69", applied)
	}
	if applied, err = s.Migrate(ctx); err != nil || len(applied) != 0 {
		t.Fatalf("second run applied %v, %v", applied, err)
	}
	if _, err := s.CreateProject(ctx, "after", ""); err != nil {
		t.Fatal(err)
	}
}
