package mcpapi

import (
	"strings"
	"testing"

	"app/internal/store"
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
