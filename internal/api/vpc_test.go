package api

import (
	"strings"
	"testing"

	"panel/internal/store"
)

func TestWorkloadVPC(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	ctx := t.Context()
	create := func(name string) string {
		return e.must(201, "POST", "/api/projects", map[string]any{"name": name})["id"].(string)
	}
	p, q := create("alpha"), create("beta")
	app := func(project, name, vpc string) string {
		t.Helper()
		data := e.must(201, "POST", "/api/projects/"+project+"/apps", map[string]any{"name": name, "port": 80, "image": "nginx", "vpc": vpc})
		if data["vpc"] != vpc {
			t.Fatal(data)
		}
		a, err := e.srv.store.GetApp(ctx, data["id"].(string))
		if err != nil {
			t.Fatal(err)
		}
		key, err := e.srv.store.WorkloadNetwork(ctx, a.ProjectID, a.ID, a.VPC)
		if err != nil || key == "" {
			t.Fatal(key, err)
		}
		return key
	}
	key := app(p, "web", "shop")
	if key != app(q, "api", "shop") || key == app(p, "admin", "other") || app(p, "one", "") == app(p, "two", "") {
		t.Fatal("incorrect network membership")
	}
	e.must(422, "POST", "/api/projects/"+p+"/apps", map[string]any{"name": "bad", "image": "nginx", "port": 80, "vpc": "../bad"})
	if code, b := e.raw("GET", "/api/vpcs", nil); code != 200 || strings.TrimSpace(string(b)) != `["other","shop"]` {
		t.Fatalf("list %d %s", code, b)
	}
	scope, err := e.srv.networkScope(ctx, p)
	if err != nil || len(scope.Apps) != 0 {
		t.Fatal(scope, err)
	}

	name := "shop"
	peers, err := e.srv.store.AppPeers(ctx, store.App{ProjectID: p, VPC: &name})
	if err != nil || len(peers) != 2 {
		t.Fatalf("VPC app peers %v %v", peers, err)
	}
	tenant := store.WithOrg(ctx, "second")
	other, err := e.srv.store.CreateProject(tenant, "outside", "")
	if err != nil {
		t.Fatal(err)
	}
	otherKey, err := e.srv.store.WorkloadNetwork(tenant, other.ID, "id", &name)
	if err != nil || otherKey == key {
		t.Fatal("same name crossed tenant permissions", err)
	}
	names, err := e.srv.store.VPCs(tenant)
	if err != nil || len(names) != 0 {
		t.Fatal(names, err)
	}
}

// The network of the project, asked for by its name: where the project has a private one it
// joins the project's apps and databases, elsewhere it is refused and never means the
// server's shared network.
func TestProjectNetworkChoice(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	ctx := t.Context()
	own := e.must(201, "POST", "/api/projects", map[string]any{"name": "own"})["id"].(string)
	legacy := e.must(201, "POST", "/api/projects", map[string]any{"name": "legacy", "private_network": false})["id"].(string)
	app := func(name string, vpc any) map[string]any {
		return map[string]any{"name": name, "image": "nginx:1", "port": 80, "vpc": vpc}
	}
	compose := map[string]any{"vpc": "@project", "compose": "services:\n  one:\n    image: nginx:1\n  two:\n    image: redis:8\n"}
	for path, body := range map[string]map[string]any{"/apps": app("web", "@project"), "/compose": compose, "/templates/signoz": {"vpc": "@project"}} {
		e.must(422, "POST", "/api/projects/"+legacy+path, body)
		if got := e.list("/api/projects/" + legacy + "/apps"); len(got) != 0 {
			t.Fatalf("%s left %v", path, got)
		}
		e.must(201, "POST", "/api/projects/"+own+path, body)
	}
	apps := e.list("/api/projects/" + own + "/apps")
	if len(apps) < 7 {
		t.Fatalf("made %d apps", len(apps))
	}
	for _, a := range apps {
		if key, err := e.srv.store.WorkloadNetwork(ctx, own, a["id"].(string), nil); a["vpc"] != nil || err != nil || key != own {
			t.Fatalf("%v on %q, %v", a, key, err)
		}
	}
	if code, b := e.raw("GET", "/api/vpcs", nil); code != 200 || strings.TrimSpace(string(b)) != "[]" {
		t.Fatalf("list %d %s", code, b)
	}

	// Back to it, by a deployment for an app that runs.
	path := "/api/apps/" + e.must(201, "POST", "/api/projects/"+own+"/apps", app("alone", ""))["id"].(string)
	set := func(want int, vpc string) map[string]any {
		t.Helper()
		return e.must(want, "PUT", path+"/vpc", map[string]any{"vpc": vpc})
	}
	if got := set(200, "@project"); got["vpc"] != nil || got["pending_vpc"] != nil {
		t.Fatalf("before the first deployment: %v", got)
	}
	set(200, "")
	deploy := func() { t.Helper(); e.must(202, "POST", path+"/deploy", nil); e.deployer.Wait() }
	deploy()
	if got := set(200, "@project"); got["vpc"] != "" || got["pending_vpc"] != "@project" || got["needs_redeploy"] != true {
		t.Fatalf("pending: %v", got)
	}
	if code, b := e.raw("GET", "/api/vpcs", nil); code != 200 || strings.TrimSpace(string(b)) != "[]" {
		t.Fatalf("list %d %s", code, b)
	}
	// The project cannot leave its network meanwhile.
	if _, err := e.srv.networkScope(ctx, own); err == nil {
		t.Fatal("project network changes with an app on its way to it")
	}
	e.ex.CrashOnStart["nginx:1"] = true
	deploy()
	if got := e.must(200, "GET", path, nil); got["vpc"] != "" || got["pending_vpc"] != "@project" {
		t.Fatalf("after a failed deployment: %v", got)
	}
	delete(e.ex.CrashOnStart, "nginx:1")
	deploy()
	if got := e.must(200, "GET", path, nil); got["vpc"] != nil || got["pending_vpc"] != nil || got["needs_redeploy"] != false {
		t.Fatalf("deployed: %v", got)
	}
	if spec := e.ex.Specs[len(e.ex.Specs)-1]; spec.ProjectNetwork != own {
		t.Fatalf("container on %q", spec.ProjectNetwork)
	}

	// Moving it to a project without a private network would open it to every team.
	if m := e.must(409, "PUT", path+"/project", map[string]any{"project_id": legacy}); m["error"].(map[string]any)["code"] != "shared_network" {
		t.Fatal(m)
	}
	path = "/api/apps/" + e.must(201, "POST", "/api/projects/"+legacy+"/apps", app("old", ""))["id"].(string)
	set(422, "@project")
}

func TestChangeRunningVPC(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	p := e.must(201, "POST", "/api/projects", map[string]any{"name": "web"})
	a := e.must(201, "POST", "/api/projects/"+p["id"].(string)+"/apps", map[string]any{"name": "web", "image": "nginx:1", "port": 80})
	path := "/api/apps/" + a["id"].(string)
	deploy := func() { t.Helper(); e.must(202, "POST", path+"/deploy", nil); e.deployer.Wait() }
	deploy()
	first := e.must(200, "GET", path, nil)["current_deployment_id"]
	change := func(v string) map[string]any { return e.must(200, "PUT", path+"/vpc", map[string]any{"vpc": v}) }
	e.must(422, "PUT", path+"/vpc", map[string]any{"vpc": "../bad"})
	saved := change("shop")
	if saved["vpc"] != nil || saved["pending_vpc"] != "shop" || saved["needs_redeploy"] != true || saved["current_deployment_id"] != first {
		t.Fatal(saved)
	}
	e.ex.CrashOnStart["nginx:1"] = true
	deploy()
	current := e.must(200, "GET", path, nil)
	if current["vpc"] != nil || current["current_deployment_id"] != first || current["pending_vpc"] != "shop" {
		t.Fatal(current)
	}
	delete(e.ex.CrashOnStart, "nginx:1")
	deploy()
	current = e.must(200, "GET", path, nil)
	if current["vpc"] != "shop" || current["pending_vpc"] != nil || current["needs_redeploy"] != false {
		t.Fatal(current)
	}
	change("")
	canceled := e.must(200, "PUT", path+"/vpc", map[string]any{"cancel": true})
	if canceled["vpc"] != "shop" || canceled["pending_vpc"] != nil {
		t.Fatal(canceled)
	}
	change("")
	deploy()
	if got := e.must(200, "GET", path, nil); got["vpc"] != "" {
		t.Fatal(got)
	}
}
