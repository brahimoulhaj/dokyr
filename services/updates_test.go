package services

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	panelconfig "app/internal/config"
	"app/internal/store"
	"app/internal/update"
)

func TestUpdateResultIsRecordedOnce(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "dokyr.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	finish := func(result string) {
		t.Helper()
		if err := os.WriteFile(update.ResultPath(dir), []byte(result), 0o600); err != nil {
			t.Fatal(err)
		}
		// Each panel start has an updater of its own, and reads the last result again.
		for range 2 {
			updater := newUpdater(t.Context(), panelconfig.Config{DataDir: dir}, st, slog.New(slog.DiscardHandler))
			updater.Info()
		}
	}

	finish(`{"from":"r/dokyr:1.0.0","to":"r/dokyr:1.1.0","ok":true,"finished_at":"2026-12-22T07:00:00Z"}`)
	finish(`{"from":"r/dokyr:1.1.0","to":"r/dokyr:1.2.0","ok":false,"error":"new panel not healthy","finished_at":"2026-12-22T08:00:00Z"}`)

	// As the Activity page asks: for one organisation.
	events, err := st.ListEvents(store.WithOrg(t.Context(), store.DefaultOrgID), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("events = %+v", events)
	}
	failed, updated := events[0], events[1]
	if updated.Action != "panel.updated" || updated.TargetName != "r/dokyr:1.1.0" || updated.Detail != "r/dokyr:1.0.0 → r/dokyr:1.1.0" {
		t.Errorf("updated = %+v", updated)
	}
	if failed.Action != "panel.update_failed" || failed.TargetName != "r/dokyr:1.2.0" || failed.Detail != "new panel not healthy" {
		t.Errorf("failed = %+v", failed)
	}
}
