package startup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
)

// SQLitePath is the file a sqlite: DATABASE_URL names, or false when it names none.
func SQLitePath(url string) (string, bool) {
	path, ok := strings.CutPrefix(url, "sqlite:")
	path, _, _ = strings.Cut(strings.TrimPrefix(path, "//"), "?")
	return path, ok && path != "" && path != ":memory:" && !strings.HasPrefix(path, "file:")
}

// Migrate brings the panel's database up to date before anything else opens it. A database
// with data is migrated on a copy that then takes its place, and the original moves to
// backupDir. When a migration fails, or the container is removed halfway, the previous panel
// therefore finds the database as it left it. It returns where the original went, or "" when
// nothing was pending or the database is new.
func Migrate(ctx context.Context, path, backupDir string, migrations []db.Migration) (string, error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) || err == nil && info.Size() == 0 {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return "", err
		}
		return "", migrateFile(ctx, path, migrations)
	}
	if err != nil {
		return "", err
	}
	if pending, err := Pending(ctx, path, migrations); err != nil || !pending {
		return "", err
	}

	live, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return "", err
	}
	defer live.Close()
	unlock, err := holdWrites(ctx, live, path)
	if err != nil {
		return "", err
	}
	defer unlock()

	working := path + ".migrating"
	removeDatabase(working) // left by a start that was cut off
	defer removeDatabase(working)
	if err := vacuumInto(ctx, live, working); err != nil {
		return "", fmt.Errorf("copy the database: %w", err)
	}
	if err := migrateFile(ctx, working, migrations); err != nil {
		return "", err
	}
	if err := os.Chmod(working, info.Mode().Perm()); err != nil {
		return "", err
	}
	if err := syncFile(working); err != nil {
		return "", err
	}

	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return "", err
	}
	var version int
	if err := live.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&version); err != nil {
		return "", err
	}
	kept := filepath.Join(backupDir, fmt.Sprintf("pre-migrate-v%d-%s.db", version, time.Now().UTC().Format("20060102T150405Z")))
	if err := os.Link(path, kept); err != nil { // backups on another disk, or no hard links
		if err := vacuumInto(ctx, live, kept); err != nil {
			return "", fmt.Errorf("keep the database from before the migration: %w", err)
		}
	}
	if err := os.Rename(working, path); err != nil {
		os.Remove(kept)
		return "", err
	}
	return kept, syncFile(filepath.Dir(path))
}

// Pending reports whether the database at path lacks any of the migrations.
func Pending(ctx context.Context, path string, migrations []db.Migration) (bool, error) {
	conn, err := db.Open(db.Config{URL: "sqlite:" + path}, sqlite.Driver)
	if err != nil {
		return false, err
	}
	defer conn.Pool().Close()
	return PendingOn(ctx, conn, migrations)
}

// PendingOn is Pending for a database that is already open.
func PendingOn(ctx context.Context, conn *db.DB, migrations []db.Migration) (bool, error) {
	statuses, err := db.Migrator{DB: conn, Migrations: migrations}.Status(ctx)
	return slices.ContainsFunc(statuses, func(s db.MigrationStatus) bool { return s.Batch == 0 }), err
}

func migrateFile(ctx context.Context, path string, migrations []db.Migration) error {
	conn, err := db.Open(db.Config{URL: "sqlite:" + path}, sqlite.Driver)
	if err != nil {
		return err
	}
	defer conn.Pool().Close()
	if _, err := (db.Migrator{DB: conn, Migrations: migrations}).Migrate(ctx); err != nil {
		return err
	}
	return checkpoint(ctx, conn.Pool(), path)
}

// holdWrites moves the write-ahead log into the database file and keeps other processes from
// writing to it, so the file alone is the whole database until the returned function runs.
func holdWrites(ctx context.Context, live *sql.DB, path string) (func(), error) {
	if err := checkpoint(ctx, live, path); err != nil {
		return nil, err
	}
	conn, err := live.Conn(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		conn.Close()
		return nil, fmt.Errorf("the database is in use: %w", err)
	}
	unlock := func() {
		_, _ = conn.ExecContext(context.WithoutCancel(ctx), `ROLLBACK`)
		conn.Close()
	}
	if err := emptyLog(path); err != nil { // written to since the checkpoint
		unlock()
		return nil, err
	}
	return unlock, nil
}

// checkpoint moves the write-ahead log of the database at path into its file.
func checkpoint(ctx context.Context, conn *sql.DB, path string) error {
	var busy, frames, moved int
	if err := conn.QueryRowContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &frames, &moved); err != nil {
		return err
	}
	return emptyLog(path)
}

func emptyLog(path string) error {
	if info, err := os.Stat(path + "-wal"); err == nil && info.Size() > 0 {
		return fmt.Errorf("another process is using %s", path)
	}
	return nil
}

func vacuumInto(ctx context.Context, conn *sql.DB, dest string) error {
	_, err := conn.ExecContext(ctx, `VACUUM INTO ?`, dest)
	return err
}

func removeDatabase(path string) {
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		os.Remove(path + suffix)
	}
}

func syncFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
