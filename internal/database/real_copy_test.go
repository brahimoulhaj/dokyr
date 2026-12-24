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
		in := input(p, "postgres", version)
		in.Name = name
		d, op, notes, err := svc.Copy(ctx, CopySource{Service: "shop-db-srv", Database: "Shop", Username: "shop", Password: "s3cret"}, in)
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

// Run on a Docker-enabled machine:
//
//	go test ./internal/database -run TestRealCopyApps -v
//
// Copies a pgvector and a Redis that run as apps of the panel, restarts the copies, and
// checks that the data is still there and usable by the application user.
func TestRealCopyApps(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Docker")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	network := fmt.Sprintf("dbapps-%d", time.Now().UnixNano())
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
	svc.AppContainer = func(_ context.Context, id string) (string, error) { return network + "-" + id, nil }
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
		_ = exec.CommandContext(c, "docker", "rm", "-f", "-v", network+"-pg", network+"-cache").Run()
		_ = ex.RemoveProjectNetworks(c, p.ID)
		_ = exec.CommandContext(c, "docker", "network", "rm", network).Run()
		ex.Close()
		st.Close()
	})
	docker := func(args ...string) string {
		t.Helper()
		out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
		if err != nil {
			t.Errorf("docker %s: %v %s", strings.Join(args, " "), err, out)
		}
		return strings.TrimSpace(string(out))
	}
	until := func(what string, args ...string) {
		t.Helper()
		for exec.CommandContext(ctx, "docker", args...).Run() != nil {
			select {
			case <-ctx.Done():
				t.Fatalf("%s never came up", what)
			case <-time.After(300 * time.Millisecond):
			}
		}
	}
	docker("run", "-d", "--name", network+"-pg", "-e", "POSTGRES_PASSWORD=s3cret", "-e", "POSTGRES_DB=shop", "pgvector/pgvector:pg17")
	docker("run", "-d", "--name", network+"-cache", "-e", "REDIS_PASSWORD=s3cret", "redis:7", "sh", "-c", `exec redis-server --requirepass "$REDIS_PASSWORD"`)
	psql := func(container, user, db, sql string) string {
		t.Helper()
		return docker("exec", container, "psql", "-X", "-q", "-A", "-t", "-h", "127.0.0.1", "-U", user, "-d", db, "-v", "ON_ERROR_STOP=1", "-c", sql)
	}
	redis := func(container, password string, args ...string) string {
		t.Helper()
		return docker(append([]string{"exec", "-e", "REDISCLI_AUTH=" + password, container, "redis-cli"}, args...)...)
	}
	until("PostgreSQL", "exec", network+"-pg", "psql", "-h", "127.0.0.1", "-U", "postgres", "-d", "shop", "-c", "SELECT 1")
	until("Redis", "exec", "-e", "REDISCLI_AUTH=s3cret", network+"-cache", "redis-cli", "-e", "PING")
	// In a schema of its own, as some projects put it: not where the panel creates it.
	psql(network+"-pg", "postgres", "shop", `CREATE SCHEMA ext; CREATE EXTENSION vector SCHEMA ext;
		CREATE TABLE items (id serial PRIMARY KEY, v ext.vector(3));
		INSERT INTO items (v) SELECT ('[' || n || ',1,1]')::ext.vector FROM generate_series(1, 500) n;
		CREATE INDEX ON items USING hnsw (v ext.vector_l2_ops);`)
	redis(network+"-cache", "s3cret", "EVAL", "for i=1,5000 do redis.call('SET','k'..i,'v'..i) end redis.call('EXPIRE','k1',100000) return 1", "0")

	copyApp := func(id, engine, want string) (store.DBInstance, map[string]string) {
		t.Helper()
		src, err := svc.AppSource(ctx, id, engine)
		if err != nil {
			t.Fatal(err)
		}
		in := input(p, engine, "")
		in.Name = id
		d, op, _, err := svc.Copy(ctx, src, in)
		if err != nil {
			t.Fatal(err)
		}
		instances = append(instances, d.ID)
		svc.Wait()
		if op, err = st.GetDBOperation(ctx, op.ID); err != nil || op.Status != "succeeded" || d.Version != want {
			t.Fatalf("copy of %s = %+v, version %s, %v", id, op, d.Version, err)
		}
		if err := svc.Action(ctx, d.ID, "restart"); err != nil {
			t.Fatal(err)
		}
		svc.Wait()
		if d, err = st.GetDBInstance(ctx, d.ID); err != nil || d.Status != "running" {
			t.Fatalf("restarted copy of %s = %+v, %v", id, d, err)
		}
		creds, err := st.DBInstanceCredentials(ctx, d.ID)
		if err != nil {
			t.Fatal(err)
		}
		return d, creds
	}
	d, _ := copyApp("pg", "postgres", "17-pgvector")
	if got := psql(ContainerName(d.ID), "app", "app", "INSERT INTO items (v) VALUES ('[9000,1,1]'); SELECT count(*) || ':' || (SELECT id FROM items ORDER BY v OPERATOR(ext.<->) '[42,1,1]' LIMIT 1) FROM items"); got != "501:42" {
		t.Errorf("copied vectors = %q", got)
	}
	d, creds := copyApp("cache", "redis", "7")
	name := ContainerName(d.ID)
	if got := redis(name, creds["password"], "DBSIZE") + redis(name, creds["password"], "GET", "k777"); got != "5000v777" {
		t.Errorf("copied keys = %q", got)
	}
	if got := redis(name, creds["password"], "TTL", "k1"); len(got) != 5 {
		t.Errorf("expiry = %q", got)
	}
	if got := redis(network+"-cache", "s3cret", "DBSIZE"); got != "5000" {
		t.Errorf("source keys = %q", got)
	}
	if out, _ := exec.CommandContext(ctx, "docker", "exec", name, "redis-cli", "PING").CombinedOutput(); !strings.Contains(string(out), "NOAUTH") {
		t.Errorf("without a password = %q", out)
	}
	if strings.Contains(docker("top", name), creds["password"]) {
		t.Error("the password is in the process list")
	}

	// A new pgvector instance has the extension ready, in databases added later too.
	in := input(p, "postgres", "18-pgvector")
	in.Name = "fresh"
	fresh, err := svc.Create(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	instances = append(instances, fresh.ID)
	svc.Wait()
	if _, err := svc.Manage(ctx, fresh.ID, "database_create", map[string]string{"name": "more"}); err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	for _, db := range []string{"app", "more"} {
		if got := psql(ContainerName(fresh.ID), "postgres", db, "SELECT '[1,2,3]'::vector"); got != "[1,2,3]" {
			t.Errorf("vector in %s = %q", db, got)
		}
	}
	if got := psql(ContainerName(fresh.ID), "app", "app", "CREATE TABLE t (v vector(3)); INSERT INTO t VALUES ('[1,2,3]'); SELECT count(*) FROM t"); got != "1" {
		t.Errorf("as the application user = %q", got)
	}
	// A workload keeps the project's network, and its access to the proxy, in place.
	if err := ex.RemoveProjectNetworks(ctx, p.ID); err == nil || !strings.Contains(err.Error(), "still used") {
		t.Errorf("removing a network in use = %v", err)
	}
}
