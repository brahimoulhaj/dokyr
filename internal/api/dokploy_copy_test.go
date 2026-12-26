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
			{"postgresId": "pg-3", "name": "maps", "appName": "maps-srv", "dockerImage": "postgis/postgis:16-3.4", "databaseName": "m", "databaseUser": "m", "databasePassword": "s3cret"},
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

// Several in one request go into the one project, the others stay out, and one that is
// already in another project is neither moved nor made twice.
func TestDokployImportSeveralServices(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	project := func(name string) string {
		return e.must(201, "POST", "/api/projects", map[string]any{"name": name})["id"].(string)
	}
	shop, blog := project("Shop"), project("Blog")
	e.must(201, "POST", "/api/projects/"+blog+"/apps", map[string]any{"name": "api", "image": "nginx:1", "port": 80})
	run := func(project string, sources ...string) map[string]map[string]any {
		t.Helper()
		out := map[string]map[string]any{}
		for _, raw := range e.must(200, "POST", "/api/projects/"+project+"/import/dokploy", map[string]any{"snapshot": copySnapshot(), "sources": sources})["apps"].([]any) {
			a := raw.(map[string]any)
			out[a["source"].(string)] = a
		}
		return out
	}
	const web, api, maps = "dokploy:application:id:a-web", "dokploy:application:id:a-api", "dokploy:postgres:id:pg-3"
	run(shop, web)
	got := run(blog, web, api, maps)
	if len(got) != 3 || got[web]["status"] != "exists" || got[web]["project_id"] != shop {
		t.Fatalf("import of three = %v", got)
	}
	for _, source := range []string{api, maps} {
		if got[source]["status"] != "created" || got[source]["project_id"] != blog {
			t.Errorf("%s = %v", source, got[source])
		}
	}
	if got[api]["name"] == "api" {
		t.Error("the imported api took the name of an app that was there")
	}
	// An empty selection must not fall back to every service.
	e.must(422, "POST", "/api/projects/"+blog+"/import/dokploy", map[string]any{"snapshot": copySnapshot(), "sources": []string{}})
	if n, m := len(e.list("/api/projects/"+shop+"/apps")), len(e.list("/api/projects/"+blog+"/apps")); n != 1 || m != 3 {
		t.Errorf("%d and %d apps, want 1 and 3", n, m)
	}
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
			} else if a["name"] == "vectors" {
				if c := a["copy"].(map[string]any); c["suggested"] != "16-pgvector" || len(c["versions"].([]any)) != 3 {
					t.Errorf("pgvector offer = %v", c)
				}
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
		"dokploy:postgres:id:pg-3":     "import it as an app",
		"dokploy:postgres:id:gone":     "no longer in Dokploy",
		"dokploy:application:id:a-web": "only a PostgreSQL, MySQL, MariaDB or Redis database",
	} {
		in["source"], in["name"] = source, "other"
		if out := e.must(422, "POST", endpoint+"/database", in); !strings.Contains(out["error"].(map[string]any)["message"].(string), want) {
			t.Errorf("%s = %v, want %q", source, out, want)
		}
	}
}

// An app imported into one project is known from the others, and can move between them.
func TestMoveApp(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	project := func(name string) string {
		return e.must(201, "POST", "/api/projects", map[string]any{"name": name})["id"].(string)
	}
	shop, blog := project("Shop"), project("Blog")
	source := map[string]any{"snapshot": copySnapshot(), "sources": []string{"dokploy:application:id:a-web"}}
	first := func(project string) map[string]any {
		t.Helper()
		return e.must(200, "POST", "/api/projects/"+project+"/import/dokploy", source)["apps"].([]any)[0].(map[string]any)
	}
	created := first(shop)
	id := created["id"].(string)
	if created["status"] != "created" || created["project_id"] != shop {
		t.Fatalf("import = %v", created)
	}
	if again := first(blog); again["status"] != "exists" || again["id"] != id || again["project_id"] != shop {
		t.Fatalf("import into another project = %v", again)
	}

	move := "/api/apps/" + id + "/project"
	e.must(422, "PUT", move, map[string]any{})
	e.must(422, "PUT", move, map[string]any{"project_id": "missing"})
	e.must(202, "POST", "/api/apps/"+id+"/deploy", nil)
	e.deployer.Wait()
	if a := e.must(200, "PUT", move, map[string]any{"project_id": blog}); a["project_id"] != blog || a["needs_redeploy"] != true {
		t.Fatalf("move = %v", a)
	}
	e.must(202, "POST", "/api/apps/"+id+"/deploy", nil)
	e.deployer.Wait()
	if a := e.must(200, "GET", "/api/apps/"+id, nil); a["needs_redeploy"] != false || a["runtime_state"] != "running" {
		t.Fatalf("deployed in its new project = %v", a)
	}
	if n := len(e.list("/api/projects/" + shop + "/apps")); n != 0 {
		t.Errorf("%d apps are left in the old project", n)
	}
	e.must(201, "POST", "/api/projects/"+shop+"/apps", map[string]any{"name": "web", "image": "nginx:1", "port": 80})
	e.must(409, "PUT", move, map[string]any{"project_id": shop})
}

func TestCopyAppDatabase(t *testing.T) {
	e := newEnv(t)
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
	svc.AppContainer = e.deployer.RunningContainer
	t.Cleanup(func() { cancel(); svc.Wait() })
	e.srv.SetDatabases(svc)
	e.signIn()
	pid := e.must(201, "POST", "/api/projects", map[string]any{"name": "Shop"})["id"].(string)
	app := func(name, image string) (string, map[string]any) {
		a := e.must(201, "POST", "/api/projects/"+pid+"/apps", map[string]any{"name": name, "image": image, "port": 5432, "environment": map[string]string{"POSTGRES_DB": "shop"}})
		return "/api/apps/" + a["id"].(string), a
	}
	web, a := app("web", "nginx:1")
	if a["database"] != "" {
		t.Errorf("nginx is a database: %v", a["database"])
	}
	e.must(422, "GET", web+"/managed-copy", nil)

	for name, image := range map[string]string{"mysql": "mysql:8.4", "mariadb": "mariadb:latest"} { // the web app's button
		if _, a := app(name, image); a["database"] != name {
			t.Errorf("%s: database = %v", image, a["database"])
		}
	}
	pg, a := app("postgres", "pgvector/pgvector:pg16")
	if a["database"] != "postgres" {
		t.Errorf("database = %v", a["database"])
	}
	e.must(422, "GET", pg+"/managed-copy", nil) // not running
	e.must(202, "POST", pg+"/deploy", nil)
	e.deployer.Wait()
	offer := e.must(200, "GET", pg+"/managed-copy", nil)
	if offer["name"] != "main" && offer["name"] != "postgres" || offer["suggested"] != "16-pgvector" || offer["engine"] != "postgres" || offer["username"] != "app" {
		t.Fatalf("offer = %v", offer)
	}
	d := e.must(202, "POST", pg+"/managed-copy", map[string]any{"name": offer["name"], "version": offer["suggested"], "database_name": offer["database_name"], "username": offer["username"]})
	svc.Wait()
	if d["engine"] != "postgres" || d["version"] != "16-pgvector" || d["project_id"] != pid {
		t.Fatalf("copy = %v", d)
	}
	offer = e.must(200, "GET", pg+"/managed-copy", nil)
	if copies := offer["copies"].([]any); len(copies) != 1 || copies[0].(map[string]any)["status"] != "succeeded" || copies[0].(map[string]any)["id"] != d["id"] {
		t.Fatalf("offer after the copy = %v", offer)
	}
	if a := e.must(200, "GET", pg, nil); a["runtime_state"] != "running" {
		t.Errorf("the app after the copy = %v", a["runtime_state"])
	}
}
