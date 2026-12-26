package api

import (
	"reflect"
	"testing"
)

// TestAppPortsAndAliases: an admin publishes ports and adds aliases; a maintainer keeps
// them but cannot change them; on a multi-tenant panel only a platform admin can.
func TestAppPortsAndAliases(t *testing.T) {
	e := newEnv(t)
	e.srv.authRate.max = 1000
	e.signIn()
	pid := e.must(201, "POST", "/api/projects", map[string]any{"name": "Mail"})["id"].(string)
	if e.must(200, "GET", "/api/projects/"+pid, nil)["private_network"] != true {
		t.Fatal("new project should use a private network")
	}
	ports := []map[string]any{{"host_port": 25, "container_port": 25}, {"host_port": 993, "container_port": 993, "protocol": "TCP"}}
	app := e.must(201, "POST", "/api/projects/"+pid+"/apps", map[string]any{"name": "wamail", "image": "stalwartlabs/stalwart:latest", "port": 8080,
		"ports": ports, "aliases": []string{"srv-captain--wamail"}})
	if got := app["ports"].([]any); len(got) != 2 || got[1].(map[string]any)["protocol"] != "tcp" {
		t.Fatalf("ports = %v", got)
	}
	if app["strategy"] != "recreate" {
		t.Fatalf("strategy = %v", app["strategy"])
	}
	path := "/api/apps/" + app["id"].(string)

	e.must(422, "PATCH", path, map[string]any{"ports": []map[string]any{{"host_port": 0, "container_port": 25}}})
	e.must(422, "PATCH", path, map[string]any{"ports": []map[string]any{{"host_port": 25, "container_port": 25, "protocol": "sctp"}}})
	e.must(422, "PATCH", path, map[string]any{"ports": []map[string]any{{"host_port": 25, "container_port": 25}, {"host_port": 25, "container_port": 26}}})
	e.must(422, "PATCH", path, map[string]any{"aliases": []string{"Not A Name!"}})
	e.must(422, "PATCH", path, map[string]any{"aliases": []string{"dokyr-proxy"}})

	e.must(403, "PATCH", path, map[string]any{"aliases": []string{"swarm-app-" + pid + "-012345"}})
	m := e.join("m@b.co", "maintainer")
	m.must(200, "PATCH", path, map[string]any{"memory_limit_mb": 128}) // keeps what the admin set
	m.must(403, "PATCH", path, map[string]any{"ports": []map[string]any{}})
	m.must(403, "PATCH", path, map[string]any{"aliases": []string{"other"}})
	m.must(403, "POST", "/api/projects/"+pid+"/apps", map[string]any{"name": "db", "image": "postgres:17", "port": 5432,
		"ports": []map[string]any{{"host_port": 2345, "container_port": 5432}}})

	e.srv.SetMultiTenant(true)
	admin := e.join("adm@b.co", "admin")
	admin.must(403, "PATCH", path, map[string]any{"aliases": []string{}})
	e.must(200, "PATCH", path, map[string]any{"aliases": []string{}}) // the first user is a platform admin
}

// The user and groups of an app are kept by changes to its other settings.
func TestAppUserAndGroups(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	pid := e.must(201, "POST", "/api/projects", map[string]any{"name": "Ops"})["id"].(string)
	file := "services:\n  jenkins:\n    image: jenkins/jenkins:lts\n    user: 1000:1000\n    group_add: [988]\n"
	created := e.must(201, "POST", "/api/projects/"+pid+"/compose", map[string]any{"compose": file})
	path := "/api/apps/" + created["apps"].([]any)[0].(map[string]any)["id"].(string)
	check := func(a map[string]any, user string, groups ...any) {
		t.Helper()
		if a["run_as"] != user || !reflect.DeepEqual(a["groups"], append([]any{}, groups...)) {
			t.Fatalf("user and groups = %v %v", a["run_as"], a["groups"])
		}
	}
	check(e.must(200, "GET", path, nil), "1000:1000", "988")
	check(e.must(200, "PATCH", path, map[string]any{"port": 8080}), "1000:1000", "988")
	check(e.must(200, "PATCH", path, map[string]any{"run_as": " jenkins ", "groups": []string{"docker", "999"}}), "jenkins", "docker", "999")
	for _, bad := range []map[string]any{{"run_as": "a b"}, {"run_as": "1:2:3"}, {"run_as": "-u"}, {"groups": []string{""}}, {"groups": []string{"a:b"}}, {"groups": make([]string, 40)}} {
		e.must(422, "PATCH", path, bad)
	}
	check(e.must(200, "PATCH", path, map[string]any{"run_as": "", "groups": []string{}}), "")
}
