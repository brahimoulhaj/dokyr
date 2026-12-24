package database

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"panel/internal/executor"
	"panel/internal/store"
)

// Run on a Docker-enabled machine:
//
//	go test ./internal/database -run TestRealCopyPostgres -v
//
// Copies a PostgreSQL that stands in for a Dokploy service into a newer managed instance,
// then changes the copied tables as the application user, and checks the source is intact.
func TestRealCopyPostgres(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Docker")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	network := fmt.Sprintf("dbcopy-%d", time.Now().UnixNano())
	ex, err := executor.NewDocker(executor.Options{Network: network, LabelPrefix: network})
	if err != nil {
		t.Fatal(err)
	}
	ping, stop := context.WithTimeout(ctx, 3*time.Second)
	err = ex.Ping(ping)
	stop()
	if err != nil {
		ex.Close()
		t.Skipf("Docker unavailable: %v", err)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	p, err := st.CreateProject(ctx, "shop", "")
	if err != nil {
		t.Fatal(err)
	}
	svc := New(ctx, st, ex)
	source := network + "-source"
	var instances []string
	t.Cleanup(func() {
		cancel()
		svc.Wait()
		c, stop := context.WithTimeout(context.Background(), time.Minute)
		defer stop()
		for _, id := range instances {
			_ = ex.RemoveContainer(c, ContainerName(id), true)
			_ = exec.CommandContext(c, "docker", "volume", "rm", VolumeName(id)).Run()
		}
		_ = exec.CommandContext(c, "docker", "rm", "-f", "-v", source).Run()
		_ = ex.RemoveProjectNetworks(c, p.ID)
		_ = exec.CommandContext(c, "docker", "network", "rm", network).Run()
		ex.Close()
		st.Close()
	})

	// Dokploy gives POSTGRES_USER its own name, so that user is the source's superuser.
	if out, err := exec.CommandContext(ctx, "docker", "run", "-d", "--name", source, "--label", "com.docker.swarm.service.name=shop-db-srv",
		"-e", "POSTGRES_USER=shop", "-e", "POSTGRES_PASSWORD=s3cret", "-e", "POSTGRES_DB=Shop", "postgres:16-alpine").CombinedOutput(); err != nil {
		t.Fatalf("start the source: %v %s", err, out)
	}
	psql := func(container, user, db, sql string) (string, error) {
		out, err := exec.CommandContext(ctx, "docker", "exec", container, "psql", "-X", "-A", "-t", "-h", "127.0.0.1", "-U", user, "-d", db, "-v", "ON_ERROR_STOP=1", "-c", sql).CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	for {
		if _, err := psql(source, "shop", "Shop", "SELECT 1"); err == nil {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("the source never came up")
		case <-time.After(300 * time.Millisecond):
		}
	}
	if out, err := psql(source, "shop", "Shop", `
		CREATE EXTENSION citext;
		CREATE EXTENSION pg_stat_statements; -- one only a superuser may create
		CREATE TYPE state AS ENUM ('new', 'paid');
		CREATE SCHEMA billing;
		CREATE TABLE billing.orders (id serial PRIMARY KEY, email citext NOT NULL, state state NOT NULL DEFAULT 'new');
		INSERT INTO billing.orders (email) SELECT 'user' || n || '@example.test' FROM generate_series(1, 5000) n;
		CREATE VIEW billing.recent AS SELECT * FROM billing.orders ORDER BY id DESC LIMIT 10;
		CREATE FUNCTION billing.total() RETURNS bigint LANGUAGE sql AS 'SELECT count(*) FROM billing.orders';`); err != nil {
		t.Fatalf("fill the source: %v %s", err, out)
	}

	copyOf := func(name, version string) (store.DBInstance, store.DBOperation) {
		t.Helper()
		in := input(p, "", version)
		in.Name = name
		d, op, notes, err := svc.CopyPostgres(ctx, CopySource{Service: "shop-db-srv", Database: "Shop", Username: "shop", Password: "s3cret"}, in)
		if err != nil {
			t.Fatal(err)
		}
		if len(notes) != 0 {
			t.Errorf("notes = %v", notes)
		}
		instances = append(instances, d.ID)
		svc.Wait()
		op, err = st.GetDBOperation(ctx, op.ID)
		if err != nil {
			t.Fatal(err)
		}
		return d, op
	}
	d, op := copyOf("main", "18")
	if op.Status != "succeeded" {
		t.Fatalf("copy = %+v", op)
	}
	copied := ContainerName(d.ID)
	for _, tc := range []struct{ user, db, sql, want string }{
		{"app", "app", "SELECT billing.total()", "5000"},
		{"app", "app", "SELECT count(*) FROM billing.recent", "10"},
		{"app", "app", "INSERT INTO billing.orders (email) VALUES ('A@b.test') RETURNING id", "5001\nINSERT 0 1"},
		{"app", "app", "SELECT count(*) FROM billing.orders WHERE email = 'a@B.TEST'", "1"},
		{"app", "app", "ALTER TABLE billing.orders ADD COLUMN note text", "ALTER TABLE"}, // what a migration does
		{"app", "app", "ALTER TYPE state ADD VALUE 'sent'", "ALTER TYPE"},
		{"app", "app", "CREATE TABLE more (id int)", "CREATE TABLE"},
		{"postgres", "app", "SELECT count(*) FROM pg_roles WHERE rolname = '" + copyRole + "'", "0"},
		{"postgres", "app", "SELECT rolsuper FROM pg_roles WHERE rolname = 'app'", "f"},
	} {
		if out, err := psql(copied, tc.user, tc.db, tc.sql); err != nil || out != tc.want {
			t.Errorf("%s: %q, want %q (%v)", tc.sql, out, tc.want, err)
		}
	}
	if out, err := psql(source, "shop", "Shop", "SELECT billing.total()"); err != nil || out != "5000" {
		t.Errorf("source after the copy: %q %v", out, err)
	}

	// A dump that cannot load leaves nothing behind, not even the temporary role.
	if out, err := psql(source, "shop", "Shop", "CREATE ROLE auditor; ALTER TABLE billing.orders ENABLE ROW LEVEL SECURITY; CREATE POLICY p ON billing.orders TO auditor USING (true)"); err != nil {
		t.Fatalf("add the policy: %v %s", err, out)
	}
	d, op = copyOf("second", "")
	if op.Status != "failed" || !strings.Contains(op.Error, "source is unchanged") || d.Version != "16" {
		t.Fatalf("copy of a database that needs a role = %+v (version %s)", op, d.Version)
	}
	if out, err := psql(ContainerName(d.ID), "postgres", "app", "SELECT (SELECT count(*) FROM pg_namespace WHERE nspname = 'billing') + (SELECT count(*) FROM pg_roles WHERE rolname = '"+copyRole+"')"); err != nil || out != "0" {
		t.Errorf("after the failed copy: %q %v", out, err)
	}
}
