package startup

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/config"
	"go.laravel.com/db"

	"app/database/migrations"
	panelconfig "app/internal/config"
)

// oldDatabase is a database as a panel from before Laravel left it, at the given schema
// version, with one account. The connection stays open, so its write-ahead log is in use
// like after a panel that was killed.
func oldDatabase(t *testing.T, path string, version int) *sql.DB {
	t.Helper()
	conn, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	run := func(query string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	run(`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at TEXT NOT NULL)`)
	files, err := filepath.Glob("../store/migrations/*.sql")
	if err != nil || len(files) < version {
		t.Fatalf("%d panel migrations, %v", len(files), err)
	}
	for i, file := range files[:version] {
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		run(string(body))
		run(`INSERT INTO schema_migrations VALUES (?, ?, 'then')`, i+1, filepath.Base(file))
	}
	run(`INSERT INTO users (id, email, password_hash, role, created_at, updated_at) VALUES ('u', 'owner@old.test', 'hash', 'owner', 'then', 'then')`)
	return conn
}

func count(t *testing.T, path, query string) int {
	t.Helper()
	conn, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var n int
	if err := conn.QueryRow(query).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

const (
	accounts      = `SELECT COUNT(*) FROM users WHERE email = 'owner@old.test'`
	schemaVersion = `SELECT MAX(version) FROM schema_migrations`
	newTables     = `SELECT COUNT(*) FROM sqlite_master WHERE name IN ('agent_instances', 'web_sessions', 'panel_jobs')`
)

func TestMigrateKeepsTheDatabaseFromBefore(t *testing.T) {
	for _, version := range []int{58, 68} {
		dir := t.TempDir()
		path, backups := filepath.Join(dir, "dokyr.db"), filepath.Join(dir, "backups")
		oldDatabase(t, path, version).Close()

		kept, err := Migrate(t.Context(), path, backups, migrations.All)
		if err != nil {
			t.Fatal(err)
		}
		if count(t, path, accounts) != 1 || count(t, path, newTables) != 3 {
			t.Fatalf("schema %d: the migrated database lacks the account or a table", version)
		}
		if filepath.Dir(kept) != backups || count(t, kept, schemaVersion) != version || count(t, kept, accounts) != 1 {
			t.Fatalf("schema %d: %q is not the database from before", version, kept)
		}

		// The next start has nothing to do.
		if kept, err := Migrate(t.Context(), path, backups, migrations.All); err != nil || kept != "" {
			t.Fatalf("second start = %q, %v", kept, err)
		}
		if files, _ := os.ReadDir(backups); len(files) != 1 {
			t.Fatalf("%d backups after two starts", len(files))
		}
	}
}

func TestFailedMigrationLeavesTheDatabaseAlone(t *testing.T) {
	dir := t.TempDir()
	path, backups := filepath.Join(dir, "dokyr.db"), filepath.Join(dir, "backups")
	oldDatabase(t, path, 58).Close()
	broken := append(migrations.All[:len(migrations.All):len(migrations.All)], db.Migration{
		Name: "9999_broken", Run: func(context.Context) error { return errors.New("broken migration") },
	})

	if _, err := Migrate(t.Context(), path, backups, broken); err == nil || !strings.Contains(err.Error(), "broken migration") {
		t.Fatalf("err = %v", err)
	}
	if v := count(t, path, schemaVersion); v != 58 || count(t, path, newTables) != 0 || count(t, path, accounts) != 1 {
		t.Fatalf("the database changed: schema %d", v)
	}
	// A container that restarts in a loop must not fill the disk with copies.
	for _, pattern := range []string{path + ".migrating*", filepath.Join(backups, "*")} {
		if left, _ := filepath.Glob(pattern); len(left) != 0 {
			t.Fatalf("left behind: %v", left)
		}
	}
}

// Changes a killed panel left in the write-ahead log are part of the database.
func TestMigrateReadsTheWriteAheadLog(t *testing.T) {
	dir := t.TempDir()
	source, path := filepath.Join(dir, "source.db"), filepath.Join(dir, "dokyr.db")
	oldDatabase(t, source, 68)
	for _, suffix := range []string{"", "-wal"} {
		body, err := os.ReadFile(source + suffix)
		if err != nil || len(body) == 0 {
			t.Fatalf("%s: %d bytes, %v", suffix, len(body), err)
		}
		if err := os.WriteFile(path+suffix, body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	kept, err := Migrate(t.Context(), path, filepath.Join(dir, "backups"), migrations.All)
	if err != nil {
		t.Fatal(err)
	}
	if count(t, path, accounts) != 1 || count(t, kept, accounts) != 1 {
		t.Fatal("the account in the write-ahead log is lost")
	}
}

func TestMigrateRefusesADatabaseInUse(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dokyr.db")
	conn := oldDatabase(t, path, 68)
	tx, err := conn.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE users SET email = 'other@old.test'`); err != nil {
		t.Fatal(err)
	}
	if _, err := Migrate(t.Context(), path, filepath.Join(dir, "backups"), migrations.All); err == nil {
		t.Fatal("migrated under a writer")
	}
}

func TestMigrateCreatesANewDatabase(t *testing.T) {
	dir := t.TempDir()
	path, backups := filepath.Join(dir, "data", "dokyr.db"), filepath.Join(dir, "backups")
	if kept, err := Migrate(t.Context(), path, backups, migrations.All); err != nil || kept != "" {
		t.Fatalf("new database = %q, %v", kept, err)
	}
	if count(t, path, newTables) != 3 {
		t.Fatal("the new database lacks a table")
	}
	if _, err := os.Stat(backups); !os.IsNotExist(err) {
		t.Fatal("a new database has nothing to back up")
	}
}

func TestEnvironmentFillsInAnOldPanelEnv(t *testing.T) {
	names := []string{"DATABASE_URL", "SESSION_DRIVER", "SESSION_TABLE", "APP_URL", "APP_KEY", "SERVER_HOST", "SERVER_PORT"}
	clear := func() {
		for _, name := range names {
			t.Setenv(name, "")
		}
	}
	cfg := panelconfig.Config{DataDir: filepath.Join(t.TempDir(), "dokyr"), PublicURL: "http://203.0.113.10"}

	clear()
	if err := Environment(config.NewEnv(map[string]string{"DOKYR_ADDR": ":9090"}), cfg); err != nil {
		t.Fatal(err)
	}
	key := os.Getenv("APP_KEY")
	for name, want := range map[string]string{
		"DATABASE_URL":   "sqlite:" + filepath.Join(cfg.DataDir, "dokyr.db"),
		"SESSION_DRIVER": "database",
		"SESSION_TABLE":  "web_sessions",
		"APP_URL":        "http://203.0.113.10",
		"SERVER_HOST":    "",
		"SERVER_PORT":    "9090",
	} {
		if got := os.Getenv(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if !strings.HasPrefix(key, "base64:") || len(key) != len("base64:")+44 {
		t.Fatalf("APP_KEY has %d characters", len(key))
	}

	clear()
	if err := Environment(config.NewEnv(nil), cfg); err != nil || os.Getenv("APP_KEY") != key {
		t.Fatalf("the second start has another key (%v)", err)
	}

	clear()
	set := map[string]string{"DATABASE_URL": "sqlite:/var/lib/dokyr/panel.db", "APP_URL": "https://panel.test", "APP_KEY": "base64:mine"}
	if err := Environment(config.NewEnv(set), cfg); err != nil {
		t.Fatal(err)
	}
	for name := range set {
		if got := os.Getenv(name); got != "" {
			t.Errorf("%s was set already and became %q", name, got)
		}
	}
}
