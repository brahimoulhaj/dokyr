package api

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"panel/internal/database"
	"panel/internal/secret"
	"panel/internal/store"
)

// Any app can be connected to a database: the list says which ones it reaches and what would
// bring the others within reach, and connecting writes the variables asked for.
func TestConnectAnyApp(t *testing.T) {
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
	project := func(name string, private bool) string {
		return e.must(201, "POST", "/api/projects", map[string]any{"name": name, "private_network": private})["id"].(string)
	}
	create := func(project, name, engine, version string, vpc any) string {
		t.Helper()
		in := map[string]any{"project_id": project, "name": name, "engine": engine, "version": version, "database_name": "app", "username": "app", "vpc": vpc}
		if engine == "redis" {
			delete(in, "database_name")
			delete(in, "username")
		}
		id := e.must(202, "POST", "/api/databases", in)["id"].(string)
		svc.Wait()
		return id
	}
	app := func(project, name string, vpc any) string {
		t.Helper()
		return e.must(201, "POST", "/api/projects/"+project+"/apps", map[string]any{"name": name, "image": "nginx:1", "port": 80, "vpc": vpc})["id"].(string)
	}
	shop, blog, old := project("shop", true), project("blog", true), project("old", false)
	main := create(shop, "main", "postgres", "17", "@project")
	create(shop, "cache", "redis", "8", "@project")
	create(shop, "alone", "postgres", "17", "")
	named := create(blog, "named", "postgres", "17", "ops")
	create(blog, "theirs", "postgres", "17", "@project")
	create(blog, "main", "postgres", "17", "@project")
	create(old, "legacy", "postgres", "17", nil)

	// What each app sees: the problem, the network to join, and whether sharing would do.
	see := func(app string) map[string]string {
		t.Helper()
		out := map[string]string{}
		for _, d := range e.list("/api/apps/" + app + "/databases") {
			key := d["name"].(string)
			if key == "main" && d["project_id"] != shop {
				key = "main of blog"
			}
			join, _ := d["join"].(string)
			share := ""
			if d["can_share"] == true {
				share = "share"
			}
			out[key] = strings.TrimRight(d["problem"].(string)+" "+join+" "+share, " ")
		}
		return out
	}
	want := func(app string, want map[string]string) {
		t.Helper()
		got := see(app)
		for name, v := range want {
			if got[name] != v {
				t.Errorf("%s = %q, want %q", name, got[name], v)
			}
		}
		if len(got) != len(want) {
			t.Errorf("databases = %v", got)
		}
	}
	web := app(shop, "web", "@project")
	want(web, map[string]string{"main": "", "cache": "", "alone": "network  share", "named": "network ops share", "theirs": "network  share",
		"main of blog": "network", "legacy": "network"})
	solo := app(shop, "solo", "")
	want(solo, map[string]string{"main": "network @project share", "cache": "network @project share", "alone": "network  share", "named": "network ops share",
		"theirs": "network  share", "main of blog": "network  share", "legacy": "network"})
	// On the server's shared network, a database cannot be opened to it, nor joined by it.
	lost := app(old, "lost", nil)
	want(lost, map[string]string{"legacy": "", "main": "network", "cache": "network", "alone": "network", "named": "network ops", "theirs": "network", "main of blog": "network"})

	// By reference, into the variables asked for.
	connect := func(want int, app string, in map[string]any) map[string]any {
		t.Helper()
		return e.must(want, "POST", "/api/apps/"+app+"/database", in)
	}
	url := map[string]any{"DATABASE_URL": "URL"}
	connect(422, web, map[string]any{"instance_id": main})
	connect(422, web, map[string]any{"instance_id": main, "variables": map[string]any{"X": "ROOT_PASSWORD"}})
	connect(422, web, map[string]any{"instance_id": main, "variables": map[string]any{"NOT A NAME": "URL"}})
	connect(422, web, map[string]any{"instance_id": named, "variables": url})
	got := connect(200, web, map[string]any{"instance_id": main, "variables": url})
	if env := got["environment"].(map[string]any); env["DATABASE_URL"] != "${db.main.URL}" {
		t.Fatalf("environment = %v", env)
	}
	// The same again changes nothing; another value takes a yes.
	connect(200, web, map[string]any{"instance_id": main, "variables": url})
	other := map[string]any{"DATABASE_URL": "HOST"}
	if m := connect(409, web, map[string]any{"instance_id": main, "variables": other}); m["error"].(map[string]any)["code"] != "variable_exists" {
		t.Fatal(m)
	}
	connect(200, web, map[string]any{"instance_id": main, "variables": other, "replace": true})

	// Another database of the instance: closed until its user has access, then by reference.
	reports, err := st.AddManagedDatabase(ctx, main, "reports")
	if err != nil {
		t.Fatal(err)
	}
	in := map[string]any{"instance_id": main, "database_id": reports.ID, "variables": url, "replace": true}
	connect(422, web, in)
	catalog, err := svc.Catalog(ctx, main)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetDatabaseGrant(ctx, catalog.Users[0].ID, reports.ID, "full"); err != nil {
		t.Fatal(err)
	}
	if env := connect(200, web, in)["environment"].(map[string]any); env["DATABASE_URL"] != "${db.main.reports.URL}" {
		t.Fatalf("environment = %v", env)
	}
	// Another user: the values, the password never shown.
	clerk, err := st.AddDatabaseUser(ctx, main, "clerk", "clerk-pass", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetDatabaseGrant(ctx, clerk.ID, reports.ID, "read_only"); err != nil {
		t.Fatal(err)
	}
	in["user_id"] = clerk.ID
	if env := connect(200, web, in)["environment"].(map[string]any); env["DATABASE_URL"] != nil {
		t.Fatalf("the password is shown: %v", env)
	}
	if a, err := st.GetApp(ctx, web); err != nil || !strings.Contains(a.Environment["DATABASE_URL"], "clerk:clerk-pass@") || !a.EnvMeta["DATABASE_URL"].Secret {
		t.Fatalf("stored = %q, %v", a.Environment["DATABASE_URL"], err)
	}
	// Back to a reference, it is a plain variable again.
	connect(200, web, map[string]any{"instance_id": main, "variables": url, "replace": true})
	if a, _ := st.GetApp(ctx, web); a.EnvMeta["DATABASE_URL"].Secret {
		t.Fatal("a reference is still marked as a secret")
	}

	// What counts is the network the next deployment puts the app on.
	connect(422, solo, map[string]any{"instance_id": main, "variables": url})
	e.must(202, "POST", "/api/apps/"+solo+"/deploy", nil)
	e.deployer.Wait()
	if m := e.must(200, "PUT", "/api/apps/"+solo+"/vpc", map[string]any{"vpc": "@project"}); m["pending_vpc"] != store.ProjectVPC {
		t.Fatal(m)
	}
	connect(200, solo, map[string]any{"instance_id": main, "variables": url})
}
