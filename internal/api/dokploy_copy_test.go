package api

import (
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"panel/internal/database"
	"panel/internal/executor"
	"panel/internal/executor/executortest"
	"panel/internal/secret"
)

// dokployDBHost runs a Dokploy PostgreSQL 16 service called shop-db-srv.
type dokployDBHost struct{ databaseTestHost }

func (dokployDBHost) ServiceContainer(_ context.Context, service string) (string, error) {
	if service != "shop-db-srv" {
		return "", executor.ErrNotFound
	}
	return "source", nil
}

func (dokployDBHost) ExecOutput(_ context.Context, _ string, c executor.Command) (string, error) {
	if strings.Contains(strings.Join(c.Args, " "), "server_version_num") {
		return "16\n", nil
	}
	return "", nil
}

func (dokployDBHost) ExecStream(_ context.Context, _ string, _ executor.Command, in io.Reader, _ io.Writer) error {
	if in != nil {
		_, err := io.Copy(io.Discard, in)
		return err
	}
	return nil
}

func copySnapshot() map[string]any {
	return dokploySnapshot(map[string]any{"projectId": "p", "name": "Shop",
		"applications": []map[string]any{
			{"applicationId": "a-web", "name": "web", "appName": "web-srv", "sourceType": "docker", "dockerImage": "nginx:1"},
			{"applicationId": "a-api", "name": "api", "appName": "api-srv", "sourceType": "docker", "dockerImage": "nginx:1"},
		},
		"postgres": []map[string]any{
			{"postgresId": "pg-1", "name": "Shop DB", "appName": "shop-db-srv", "dockerImage": "postgres:16-alpine", "databaseName": "shop", "databaseUser": "postgres", "databasePassword": "s3cret"},
			{"postgresId": "pg-2", "name": "vectors", "appName": "vec-srv", "dockerImage": "pgvector/pgvector:pg16", "databaseName": "v", "databaseUser": "v", "databasePassword": "s3cret"},
		},
		"compose": []map[string]any{{"composeId": "c-1", "name": "monitoring", "appName": "monitoring-x"}},
	})
}

// One service at a time, without the others being touched or having to be valid.
func TestDokployImportOneService(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	pid := e.must(201, "POST", "/api/projects", map[string]any{"name": "Shop"})["id"].(string)
	endpoint := "/api/projects/" + pid + "/import/dokploy"

	list := e.must(200, "POST", endpoint, map[string]any{"snapshot": copySnapshot(), "dry_run": true})
	sources := map[string]string{}
	for _, raw := range list["apps"].([]any) {
		a := raw.(map[string]any)
		sources[a["name"].(string)] = a["source"].(string)
		if a["copy"] != nil {
			t.Errorf("%v offers a copy without a database service", a["name"])
		}
	}
	compose := false
	for _, raw := range list["notes"].([]any) {
		n := raw.(map[string]any)
		compose = compose || n["app"] == "monitoring" && n["kind"] == "skipped"
	}
	if !compose {
		t.Errorf("the Compose stack is not reported: %v", list["notes"])
	}

	one := e.must(200, "POST", endpoint, map[string]any{"snapshot": copySnapshot(), "sources": []string{sources["api"]}})
	if apps := one["apps"].([]any); len(apps) != 1 || apps[0].(map[string]any)["name"] != "api" || apps[0].(map[string]any)["status"] != "created" {
		t.Fatalf("import of one = %v", one["apps"])
	}
	if apps := e.list("/api/projects/" + pid + "/apps"); len(apps) != 1 {
		t.Fatalf("%d apps, want 1", len(apps))
	}
	e.must(422, "POST", endpoint, map[string]any{"snapshot": copySnapshot(), "sources": []string{"dokploy:application:id:gone"}})
}

func TestDokployCopyDatabase(t *testing.T) {
	e := newEnv(t)
	e.srv.authRate.max = 1000
	box, err := secret.LoadOrCreate(filepath.Join(t.TempDir(), "key"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if _, err := e.srv.store.UseSecrets(ctx, box); err != nil {
		t.Fatal(err)
	}
	svc := database.New(ctx, e.srv.store, dokployDBHost{databaseTestHost{executortest.New()}})
	svc.Poll = time.Millisecond
	t.Cleanup(func() { cancel(); svc.Wait() })
	e.srv.SetDatabases(svc)
	e.signIn()
	pid := e.must(201, "POST", "/api/projects", map[string]any{"name": "Shop"})["id"].(string)
	endpoint := "/api/projects/" + pid + "/import/dokploy"

	offer := func() map[string]any {
		t.Helper()
		var found map[string]any
		for _, raw := range e.must(200, "POST", endpoint, map[string]any{"snapshot": copySnapshot(), "dry_run": true})["apps"].([]any) {
			a := raw.(map[string]any)
			if a["kind"] == "postgres" && a["name"] == "shop-db" {
				found = a
			} else if a["copy"] != nil {
				t.Errorf("%v offers a copy", a["name"])
			}
		}
		return found
	}
	db := offer()
	c := db["copy"].(map[string]any)
	if c["name"] != "shop-db" || c["version"] != "16" || c["database_name"] != "shop" || c["username"] != "app" || len(c["copies"].([]any)) != 0 {
		t.Fatalf("offer = %v", c)
	}
	in := map[string]any{"snapshot": copySnapshot(), "source": db["source"], "name": c["name"], "version": "17", "database_name": c["database_name"], "username": c["username"]}

	m := e.join("m@b.co", "maintainer")
	m.must(403, "POST", endpoint+"/database", in)

	out := e.must(202, "POST", endpoint+"/database", in)
	svc.Wait()
	if out["version"] != "17" || out["operation"] == nil {
		t.Fatalf("copy = %v", out)
	}
	if op := e.must(200, "GET", "/api/database-operations/"+out["operation"].(map[string]any)["id"].(string), nil); op["status"] != "succeeded" {
		t.Fatalf("operation = %v", op)
	}
	// Listed as copied, with a free name for the next one.
	c = offer()["copy"].(map[string]any)
	if copies := c["copies"].([]any); len(copies) != 1 || copies[0].(map[string]any)["id"] != out["id"] || copies[0].(map[string]any)["status"] != "succeeded" || c["name"] != "shop-db-2" {
		t.Fatalf("offer after the copy = %v", c)
	}

	for source, want := range map[string]string{
		"dokploy:postgres:id:pg-2":     "import it as an app",
		"dokploy:postgres:id:gone":     "no longer in Dokploy",
		"dokploy:application:id:a-web": "only a PostgreSQL database",
	} {
		in["source"], in["name"] = source, "other"
		if out := e.must(422, "POST", endpoint+"/database", in); !strings.Contains(out["error"].(map[string]any)["message"].(string), want) {
			t.Errorf("%s = %v, want %q", source, out, want)
		}
	}
}
