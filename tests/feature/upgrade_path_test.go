package feature_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/url"
	"path/filepath"
	"testing"

	"go.laravel.com/laraveltest"

	"app/bootstrap"
	"app/database/migrations"
	"app/internal/account"
	"app/internal/startup"
	"app/internal/store"
)

func TestExistingServerDatabaseUpgradesAndEveryAccountLogsIn(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "existing-panel.db")
	ctx := context.Background()

	// 1. Seed a pre-Laravel Dokyr SQLite database using only internal/store + internal/account.
	legacyStore, err := store.Open(dbPath, "")
	if err != nil {
		t.Fatalf("open legacy store: %v", err)
	}
	if _, err := legacyStore.Migrate(ctx); err != nil {
		t.Fatalf("migrate legacy store: %v", err)
	}
	legacyAccounts := account.New(legacyStore)
	owner, err := legacyAccounts.CreateOwner(ctx, "owner@legacy.test", "legacy-owner-pass")
	if err != nil {
		t.Fatalf("create legacy owner: %v", err)
	}
	_, adminTok, err := legacyAccounts.Invite(ctx, owner.ID, "admin@legacy.test", account.RoleAdmin)
	if err != nil {
		t.Fatalf("invite legacy admin: %v", err)
	}
	if _, err := legacyAccounts.AcceptInvite(ctx, adminTok, "legacy-admin-pass"); err != nil {
		t.Fatalf("accept legacy admin: %v", err)
	}
	_, maintTok, err := legacyAccounts.Invite(ctx, owner.ID, "maint@legacy.test", account.RoleMaintainer)
	if err != nil {
		t.Fatalf("invite legacy maintainer: %v", err)
	}
	if _, err := legacyAccounts.AcceptInvite(ctx, maintTok, "legacy-maint-pass"); err != nil {
		t.Fatalf("accept legacy maintainer: %v", err)
	}
	if _, err := legacyStore.CreateProject(ctx, "Legacy Project", "pre-upgrade"); err != nil {
		t.Fatalf("create legacy project: %v", err)
	}
	if err := legacyStore.Close(); err != nil {
		t.Fatalf("close legacy store: %v", err)
	}
	// The newest release before Laravel stops at schema 68.
	backToSchema68(t, dbPath)

	// 2. Boot the Laravel Go app against that existing DB with database sessions on web_sessions.
	environment := laraveltest.Env(map[string]string{
		"APP_ENV":              "testing",
		"APP_DEBUG":            "true",
		"BROADCAST_CONNECTION": "discard",
		"CACHE_STORE":          "memory",
		"DATABASE_URL":         "sqlite://" + dbPath,
		"INERTIA_SSR":          "false",
		"MAIL_MAILER":          "log",
		"OTEL_SDK_DISABLED":    "true",
		"QUEUE_CONNECTION":     "sync",
		"SESSION_DRIVER":       "database",
		"SESSION_TABLE":        "web_sessions",
	})
	client := laraveltest.New(t, bootstrap.Options(), environment)

	// An update that skipped the migrations must not pass for a working panel.
	client.Get("/api/health").AssertStatus(http.StatusServiceUnavailable)
	backups := filepath.Join(filepath.Dir(dbPath), "backups")
	kept, err := startup.Migrate(ctx, dbPath, backups, migrations.All)
	if err != nil || kept == "" {
		t.Fatalf("migrate at startup = %q, %v", kept, err)
	}
	client = laraveltest.New(t, bootstrap.Options(), environment)
	client.Get("/api/health").AssertOK()

	// 3. Every existing account logs in with their original PBKDF2 password and sees the legacy project.
	creds := []struct {
		email    string
		password string
	}{
		{"owner@legacy.test", "legacy-owner-pass"},
		{"admin@legacy.test", "legacy-admin-pass"},
		{"maint@legacy.test", "legacy-maint-pass"},
	}
	for _, tc := range creds {
		browser := client.NewBrowser()
		browser.Post("/login", url.Values{
			"email":    {tc.email},
			"password": {tc.password},
		}).AssertRedirect("/")
		browser.Get("/projects").AssertOK().AssertInertia("projects/Index").AssertProp("projects.0.name", "Legacy Project")
	}
}

func backToSchema68(t *testing.T, path string) {
	t.Helper()
	conn, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Exec(`ALTER TABLE users DROP COLUMN remember_token; DELETE FROM schema_migrations WHERE version > 68`); err != nil {
		t.Fatal(err)
	}
}
