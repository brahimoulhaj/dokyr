package api

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"panel/internal/auth"
	"panel/internal/database"
	"panel/internal/secret"
	"panel/internal/store"
)

func TestDatabaseSharing(t *testing.T) {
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
	data, sites := project("data"), project("sites")
	create := func(project, name string, vpc any) string {
		t.Helper()
		d := e.must(202, "POST", "/api/databases", map[string]any{"project_id": project, "name": name, "engine": "mariadb", "version": "11.8", "database_name": "app", "username": "app", "vpc": vpc})
		svc.Wait()
		if d["shared"] != false {
			t.Fatalf("shared from the start: %v", d)
		}
		return d["id"].(string)
	}
	id := create(data, "main", "")
	path := "/api/databases/" + id + "/sharing"
	on, off := map[string]any{"shared": true}, map[string]any{"shared": false}

	// Admins and the owner, in a browser session.
	maintainer, admin := e.join("m@b.co", "maintainer"), e.join("adm@b.co", "admin")
	maintainer.must(403, "PUT", path, on)
	users, err := st.ListUsers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAPIToken(ctx, users[0].ID, "api", auth.HashToken("api-token")); err != nil {
		t.Fatal(err)
	}
	if code, m := e.as().call("PUT", path, on, "Authorization", "Bearer api-token"); code != 403 {
		t.Fatalf("API token = %d %v", code, m)
	}
	if code, _ := e.as().call("PUT", path, on); code != 401 {
		t.Fatalf("signed out = %d", code)
	}
	e.must(422, "PUT", path, map[string]any{})
	if d, err := st.GetDBInstance(ctx, id); err != nil || d.Shared {
		t.Fatalf("shared by a refused request: %v", err)
	}
	if d := admin.must(200, "PUT", path, on); d["shared"] != true {
		t.Fatal(d)
	}
	maintainer.must(403, "PUT", path, off)
	if d := maintainer.must(200, "GET", "/api/databases/"+id, nil); d["shared"] != true {
		t.Fatal(d)
	}
	legacy := e.must(201, "POST", "/api/projects", map[string]any{"name": "legacy", "private_network": false})["id"].(string)
	e.must(422, "PUT", "/api/databases/"+create(legacy, "old", nil)+"/sharing", on)

	// Another team cannot see it, let alone change it.
	outsider, err := st.CreateUser(ctx, "out@b.co", "hash", "owner")
	if err != nil {
		t.Fatal(err)
	}
	org, err := st.CreateOrganization(ctx, "Second", "second", outsider.ID)
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := st.CreateProject(store.WithOrg(ctx, org.ID), "theirs", "")
	if err != nil {
		t.Fatal(err)
	}
	isolated := ""
	theirs, err := st.CreateDBInstance(ctx, store.DBInstance{ProjectID: foreign.ID, Name: "theirs", Engine: "mariadb", Version: "11.8", DatabaseName: "app", Username: "app", VPC: &isolated}, map[string]string{"password": "x"})
	if err != nil {
		t.Fatal(err)
	}
	e.must(404, "PUT", "/api/databases/"+theirs.ID+"/sharing", on)

	// An app of another project, on its own network, can be connected to it, until one of
	// the same name is on that network.
	app := e.must(201, "POST", "/api/projects/"+sites+"/templates/wordpress", map[string]any{"name": "blog", "vpc": "web"})["app"].(map[string]any)["id"].(string)
	connect := func(want int) map[string]any {
		t.Helper()
		return e.must(want, "POST", "/api/apps/"+app+"/database", map[string]any{"instance_id": id})
	}
	if env := connect(200)["environment"].(map[string]any); !strings.Contains(env["WORDPRESS_DB_HOST"].(string), "${db.main.") {
		t.Fatalf("environment = %v", env)
	}
	create(sites, "main", "web")
	connect(422)
	e.must(200, "PUT", path, off)
	connect(422)

	events := map[string]int{}
	list, err := st.ListEvents(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range list {
		if ev.TargetID == id {
			events[ev.Action]++
		}
	}
	if events["database.share"] != 1 || events["database.unshare"] != 1 {
		t.Fatalf("audit = %v", events)
	}
}
