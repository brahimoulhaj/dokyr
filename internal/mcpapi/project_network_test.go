package mcpapi

import (
	"app/internal/executor"
	"context"
	"testing"
)

type twoServices struct{}

func (twoServices) MigrateProject(_ context.Context, _ executor.NetworkScope, _ bool, _ string, commit func(executor.NetworkPlan) error) (executor.NetworkPlan, error) {
	plan := executor.NetworkPlan{Services: 2}
	if commit != nil {
		return plan, commit(plan)
	}
	return plan, nil
}

func TestOptionalProjectNetwork(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	e.srv.SetProjectMigrator(twoServices{}, t.TempDir())
	shared := map[string]any{"name": "shared", "private_network": false}
	p := e.must(201, "POST", "/api/projects", shared)
	path := "/api/projects/" + p["id"].(string)
	url := path + "/network"
	check := func(private bool, phase string) {
		t.Helper()
		got := e.must(200, "GET", path, nil)
		if got["private_network"] != private || got["network_phase"] != phase {
			t.Fatalf("unexpected project %v", got)
		}
	}
	step := func(reverse bool) {
		t.Helper()
		plan := e.must(200, "GET", url, nil)
		e.must(200, "POST", url, map[string]any{"private_network": plan["private_network"], "phase": plan["phase"], "confirm": true, "reverse": reverse})
	}
	plan := e.must(200, "GET", url, nil)
	if plan["private_network"] != true {
		t.Fatal(plan)
	}
	check(false, "")
	request := map[string]any{"private_network": true, "phase": ""}
	e.must(422, "POST", url, request)
	request["confirm"] = true
	e.must(200, "POST", url, request)
	check(true, "")
	e.must(409, "POST", url, request)
	step(false)
	check(false, "")
	e.must(201, "POST", path+"/apps", map[string]any{"name": "web", "image": "nginx:1", "port": 80})
	step(false)
	check(false, "prepare")
	step(true)
	check(false, "switch")
	step(false)
	check(false, "")
	step(false)
	step(false)
	check(true, "switch")
	step(false)
	check(true, "")
	m := e.join("m@b.co", "maintainer")
	m.must(403, "GET", url, nil)
	m.must(403, "POST", url, request)
	m.must(403, "POST", "/api/projects", map[string]any{"name": "another", "private_network": false})
}
