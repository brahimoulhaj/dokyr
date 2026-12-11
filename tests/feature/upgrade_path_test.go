package feature_test

import (
	"context"
	"net/url"
	"path/filepath"
	"testing"

	"go.laravel.com/laraveltest"

	"app/bootstrap"
	"app/internal/account"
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

	// 2. Boot the Laravel Go app against that existing DB with database sessions on web_sessions.
	client := laraveltest.New(t, bootstrap.Options(), laraveltest.Env(map[string]string{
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
	}))

	client.Command("migrate").AssertSuccessful()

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
