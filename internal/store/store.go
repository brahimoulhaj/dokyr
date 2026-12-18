// Package store is the SQLite persistence layer: the panel's single source of truth.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"app/internal/secret"
	"app/internal/store/sqlcgen"
)

// ErrNotFound is returned when a single-row lookup matches nothing.
var ErrNotFound = errors.New("store: not found")

const timeLayout = "2006-01-02T15:04:05Z"

// Querier is what the store's SQL runs on: a *sql.DB or *sql.Tx, or a connection the
// Laravel app owns (which may be inside its own transaction).
type Querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	PrepareContext(ctx context.Context, query string) (*sql.Stmt, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Tx is a transaction begun on a Querier.
type Tx interface {
	Querier
	Commit() error
	Rollback() error
}

func rollback(tx Tx) {
	if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		slog.Error("store transaction rollback failed", "error", err)
	}
}

type Store struct {
	db        Querier
	pool      *sql.DB // nil when the store wraps someone else's connection (FromConn)
	begin     func(context.Context) (Tx, error)
	q         *sqlcgen.Queries // the typed queries of internal/store/queries (sqlc); see sqlc.yaml
	path      string
	backupDir string
	box       *secret.Box // encrypts app environments; nil only in tests and tools that never touch apps
	eventHook func(Event)
	dsn       string
	changes   *Changes
}

// Open opens (creating if needed) the SQLite database at path in WAL mode.
// backupDir receives a copy of the database before pending migrations run.
func Open(path, backupDir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	dsn := "file:" + path +
		"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)&_txlock=immediate"
	changes := &Changes{subs: map[*Subscription]struct{}{}}
	changeHubs.Store(dsn, changes) // before the first connection opens
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		changeHubs.Delete(dsn)
		return nil, err
	}
	if err := db.Ping(); err != nil {
		db.Close()
		changeHubs.Delete(dsn)
		return nil, fmt.Errorf("open database: %w", err)
	}
	return &Store{db: db, pool: db, begin: beginOn(db), q: sqlcgen.New(db), path: path, backupDir: backupDir, dsn: dsn, changes: changes}, nil
}

// FromDB wraps a database someone else opened and owns. It reads and writes like any
// Store but takes no pre-migration backups and announces no changes to this process's
// subscribers.
func FromDB(db *sql.DB) *Store {
	return &Store{db: db, pool: db, begin: beginOn(db), q: sqlcgen.New(db)}
}

// FromConn wraps a connection the Laravel app owns, so the store's queries join whatever
// transaction it is in; begin starts a transaction (or savepoint) on it. Like FromDB, it
// announces no changes.
func FromConn(conn Querier, begin func(context.Context) (Tx, error), box *secret.Box) *Store {
	return &Store{db: conn, begin: begin, q: sqlcgen.New(conn), box: box}
}

func beginOn(db *sql.DB) func(context.Context) (Tx, error) {
	return func(ctx context.Context) (Tx, error) { return db.BeginTx(ctx, nil) }
}

func (s *Store) Close() error {
	changeHubs.Delete(s.dsn)
	return s.pool.Close()
}

// Changes announces which tables each committed write touched.
func (s *Store) Changes() *Changes { return s.changes }

// Ping reports whether the database answers.
func (s *Store) Ping(ctx context.Context) error { return s.pool.PingContext(ctx) }

func fmtTime(t time.Time) string { return t.UTC().Format(timeLayout) }

func parseTime(v string) time.Time {
	t, _ := time.Parse(timeLayout, v)
	return t
}

func now() string { return fmtTime(time.Now()) }
