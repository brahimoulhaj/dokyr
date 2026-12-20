package api

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"panel/internal/executor"
)

type testSwarm struct{ calls int }

func (*testSwarm) ServiceHosts(context.Context) (map[string]executor.ServicePlacement, error) {
	return nil, nil
}

func (*testSwarm) SwarmNodes(context.Context) ([]executor.SwarmNode, error) {
	return []executor.SwarmNode{{ID: "aaaaaaaaaaaaaaaaaaaaaaaaa", Version: "7", Role: "worker", State: "ready", Availability: "active"}}, nil
}

func (s *testSwarm) SetWorkerAvailability(_ context.Context, id, version, state string) error {
	s.calls++
	if id != "worker" || version != "7" || state != "drain" {
		return executor.ErrNodeChanged
	}
	return nil
}

func TestSwarmNodeAccess(t *testing.T) {
	e := newEnv(t)
	const nodes = "/api/docker/nodes"
	const action = nodes + "/worker/availability"
	change := map[string]any{"availability": "drain", "version": "7"}
	e.must(401, "GET", nodes, nil)
	e.signIn()
	if e.must(200, "GET", nodes, nil)["enabled"] != false {
		t.Fatal("standalone reported Swarm")
	}
	e.must(409, "PUT", action, change)
	sw := &testSwarm{}
	e.srv.SetSwarm(sw, 1)
	admin := e.join("admin@example.com", "admin")
	admin.must(403, "GET", nodes, nil)
	admin.must(403, "PUT", action, change)
	token := e.must(201, "POST", "/api/tokens", map[string]any{"name": "test"})["token"].(string)
	if code, _ := e.bearer(token, "GET", nodes, nil); code != 403 {
		t.Fatal(code)
	}
	got := e.must(200, "GET", nodes, nil)
	if got["enabled"] != true || len(got["nodes"].([]any)) != 1 {
		t.Fatal(got)
	}
	e.must(400, "PUT", action, map[string]any{"version": "7", "availability": "manager"})
	e.must(409, "PUT", action, map[string]any{"version": "6", "availability": "drain"})
	e.must(204, "PUT", action, change)
	if sw.calls != 2 {
		t.Fatalf("unexpected updates: %d", sw.calls)
	}
}

type testMigration struct {
	testSwarm
	enabled bool
}

func (m *testMigration) Hybrid() bool { return m.enabled }
func (m *testMigration) CheckMigration(context.Context) (executor.MigrationPlan, error) {
	return executor.MigrationPlan{Containers: 4}, nil
}
func (m *testMigration) Migrate(_ context.Context, _ string, backup func() error, persist func(string) error) error {
	if err := backup(); err != nil {
		return err
	}
	if err := persist("overlay-id"); err != nil {
		return err
	}
	m.enabled = true
	return nil
}

func TestHybridMigration(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	dir := t.TempDir()
	e.srv.SetMigration(&testMigration{}, dir)
	pid := e.must(201, "POST", "/api/projects", map[string]any{"name": "Migration"})["id"].(string)
	app := e.must(201, "POST", "/api/projects/"+pid+"/apps", map[string]any{"name": "web", "image": "nginx", "port": 80})
	target := "/api/docker/runtime/" + app["id"].(string)
	const path = "/api/docker/migration"
	body := map[string]any{"backups": true, "address": "10.1.2.3"}
	runtime := map[string]any{"runtime": "swarm"}
	admin := e.join("admin@example.com", "admin")
	admin.must(403, "POST", path, body)
	admin.must(403, "GET", path, nil)
	e.must(409, "PUT", target, runtime)
	e.must(200, "GET", path, nil)
	e.must(422, "POST", path, map[string]any{"address": "10.1.2.3"})
	result := e.must(200, "POST", path, body)
	if info, err := os.Stat(result["snapshot"].(string)); err != nil || info.Size() == 0 {
		t.Fatal("missing snapshot", err)
	}
	if id, err := os.ReadFile(filepath.Join(dir, "swarm-overlay")); err != nil || string(id) != "overlay-id" {
		t.Fatal("missing mode marker", err)
	}
	e.must(409, "POST", path, body)
	admin.must(403, "PUT", target, runtime)
	e.must(422, "PUT", target, map[string]any{"runtime": "invalid"})
	e.must(204, "PUT", target, runtime)
	got := e.must(200, "GET", "/api/docker/nodes", nil)
	item := got["apps"].([]any)[0].(map[string]any)
	if got["mode"] != "hybrid" || item["swarm"] != true || item["current"] != "" {
		t.Fatal(got)
	}
}

func TestSwarmPlacementAccess(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	e.srv.SetSwarm(&testSwarm{}, 1)
	pid := e.must(201, "POST", "/api/projects", map[string]any{"name": "Placement"})["id"].(string)
	app := e.must(201, "POST", "/api/projects/"+pid+"/apps", map[string]any{"name": "web", "image": "nginx", "port": 80})
	target := "/api/docker/runtime/" + app["id"].(string)
	pin := map[string]any{"runtime": "worker:aaaaaaaaaaaaaaaaaaaaaaaaa"}
	e.join("admin@example.com", "admin").must(403, "PUT", target, pin)
	for _, mode := range []string{"standalone", "spread", "worker:unknown"} {
		e.must(422, "PUT", target, map[string]any{"runtime": mode})
	}
	e.must(204, "PUT", target, pin)
	item := e.must(200, "GET", "/api/docker/nodes", nil)["apps"].([]any)[0].(map[string]any)
	if item["runtime"] != pin["runtime"] || item["current"] != "" {
		t.Fatal(item)
	}
}

func TestWireGuardMigration(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	e.srv.SetMigration(&testMigration{}, t.TempDir())
	calls := 0
	e.srv.SetWireGuard(func(_ context.Context, _ string) (string, error) {
		calls++
		if calls == 1 {
			return "dokyr-key 2du7/I/qg6BiFdc089V4xym66ZqI6H66IxxQ9p3wPHw=", nil
		}
		return "dokyr-address 192.168.231.2", nil
	})
	const path = "/api/docker/wireguard/peers"
	const migrate = "/api/docker/migration"
	peer := map[string]any{"endpoint": "192.168.252.15", "public_key": "2du7/I/qg6BiFdc089V4xym66ZqI6H66IxxQ9p3wPH0="}
	e.must(409, "POST", path, peer)
	e.must(422, "POST", migrate, map[string]any{"wireguard": true})
	e.must(422, "POST", migrate, map[string]any{"wireguard": true, "backups": true, "address": "10.0.0.1"})
	if calls != 0 {
		t.Fatal("unconfirmed migration ran a host command")
	}
	e.must(200, "POST", migrate, map[string]any{"wireguard": true, "backups": true})
	e.join("admin@example.com", "admin").must(403, "POST", path, peer)
	token := e.must(201, "POST", "/api/tokens", map[string]any{"name": "test"})["token"].(string)
	if code, _ := e.bearer(token, "POST", path, peer); code != 403 {
		t.Fatal(code)
	}
	e.must(422, "POST", path, map[string]any{"endpoint": "$(id)"})
	if calls != 1 {
		t.Fatal("unauthorized or malformed peer reached host")
	}
	for range 2 {
		if got := e.must(200, "POST", path, peer); got["address"] != "192.168.231.2" {
			t.Fatal(got)
		}
	}
}
