package api

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"panel/internal/database"
	"panel/internal/secret"
)

// The refusals of a name, as a form shows them, and the way out of a clash.
func TestDatabaseNamesAPI(t *testing.T) {
	e := newEnv(t)
	box, err := secret.LoadOrCreate(filepath.Join(t.TempDir(), "key"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, st := t.Context(), e.srv.store
	if _, err := st.UseSecrets(ctx, box); err != nil {
		t.Fatal(err)
	}
	e.signIn()
	svc := database.New(ctx, st, databaseTestHost{e.ex})
	svc.Poll = time.Millisecond
	t.Cleanup(svc.Wait)
	e.srv.SetDatabases(svc)
	project := func(name string) string {
		return e.must(201, "POST", "/api/projects", map[string]any{"name": name})["id"].(string)
	}
	body := func(project, name, vpc string) map[string]any {
		return map[string]any{"project_id": project, "name": name, "engine": "postgres", "version": "18", "database_name": "app", "username": "app", "vpc": vpc}
	}
	create := func(project, name, vpc string) string {
		t.Helper()
		d := e.must(202, "POST", "/api/databases", body(project, name, vpc))
		svc.Wait()
		return d["id"].(string)
	}
	refused := func(method, path string, body map[string]any, want string) {
		t.Helper()
		if m := e.must(409, method, path, body); !strings.Contains(m["error"].(map[string]any)["message"].(string), want) {
			t.Fatalf("%s %s = %v, want %q", method, path, m, want)
		}
	}
	data, sites := project("data"), project("sites")
	one := create(data, "main", "web")
	refused("POST", "/api/databases", body(sites, "main", "web"), "the network web already has a database named main, in project data")
	refused("POST", "/api/databases", body(data, "main", ""), "already exists in the project")

	two := create(sites, "main", "")
	on := map[string]any{"shared": true}
	e.must(200, "PUT", "/api/databases/"+one+"/sharing", on)
	refused("PUT", "/api/databases/"+two+"/sharing", on, "a database named main is already accessible from all projects, in project data")

	// A template's own database is named after the app, and leaves nothing behind.
	create(data, "blog-db", "web")
	refused("POST", "/api/projects/"+sites+"/templates/wordpress", map[string]any{"name": "blog", "vpc": "web", "database": map[string]any{}}, "already has a database named blog-db")
	if apps, err := st.ListApps(ctx, sites); err != nil || len(apps) != 0 {
		t.Fatalf("left behind: %v %v", apps, err)
	}

	path := "/api/databases/" + two
	if d := e.must(200, "PATCH", path, map[string]any{"name": "cache"}); d["name"] != "cache" || d["id"] != two {
		t.Fatalf("renamed = %v", d)
	}
	e.must(200, "PUT", path+"/sharing", on)
	refused("PATCH", path, map[string]any{"name": "main"}, "already accessible from all projects")
	e.must(422, "PATCH", path, map[string]any{"name": "Not valid"})
	e.must(422, "PATCH", path, map[string]any{"name": ""})
	e.must(422, "PATCH", path, map[string]any{"name": "other", "project_id": data})
	e.must(422, "PATCH", path, map[string]any{})
	e.must(200, "PATCH", path, map[string]any{"name": "cache"})
	list, err := st.ListEvents(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	renames := 0
	for _, ev := range list {
		if ev.Action == "database.rename" && ev.TargetID == two && ev.Detail == "main → cache" {
			renames++
		}
	}
	if renames != 1 {
		t.Fatalf("%d renames in the activity log", renames)
	}
}
