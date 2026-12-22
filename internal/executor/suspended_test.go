package executor

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/moby/moby/api/types/swarm"
)

// While Swarm is unavailable the host must never be taken for a standalone one: that would
// recreate a Swarm database as a second container on the same volume, or put a bridge in
// place of the overlay. Any request that changes Docker fails this test.
func TestSuspendedSwarm(t *testing.T) {
	for _, hybrid := range []bool{false, true} {
		for _, reach := range []string{"daemon left the swarm", "service list is empty"} {
			var back atomic.Bool
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				enc := json.NewEncoder(w)
				fail := func(code int, msg string) {
					w.WriteHeader(code)
					enc.Encode(map[string]string{"message": msg})
				}
				path := r.URL.Path
				if r.Method != "GET" && r.Method != "HEAD" {
					t.Errorf("changed Docker: %s %s", r.Method, path)
				}
				switch {
				case strings.HasSuffix(path, "/_ping"):
					w.Header().Set("API-Version", "1.52")
				case strings.HasSuffix(path, "/nodes"):
					if back.Load() {
						enc.Encode([]map[string]any{{"ID": "node1", "ManagerStatus": map[string]bool{"Leader": true}}})
						return
					}
					fail(503, "This node is not a swarm manager.")
				case strings.HasSuffix(path, "/services"):
					if reach == "service list is empty" || back.Load() {
						enc.Encode([]swarm.Service{})
						return
					}
					fail(503, "This node is not a swarm manager.")
				case strings.Contains(path, "/services/"):
					fail(404, "service not found")
				case strings.HasSuffix(path, "/containers/json"):
					enc.Encode([]any{})
				case strings.HasSuffix(path, "/containers/test/json"):
					enc.Encode(map[string]any{"Id": "panel", "NetworkSettings": map[string]any{"Networks": map[string]any{
						"test": map[string]string{"NetworkID": "bridge"}, "test-swarm": map[string]string{"NetworkID": "overlay"}}}})
				case strings.HasSuffix(path, "/networks"):
					enc.Encode([]any{map[string]any{"Id": "p", "Name": "test-project-abc-swarm", "Driver": "overlay", "Attachable": true,
						"Labels": map[string]string{"test.managed": "true", "test.project": "ABC"}}})
				case strings.Contains(path, "/networks/") && back.Load():
					enc.Encode(map[string]any{"Id": "overlay", "Driver": "overlay", "Attachable": true})
				case strings.HasSuffix(path, "/networks/test") && hybrid:
					enc.Encode(map[string]any{"Id": "bridge", "Driver": "bridge"})
				default:
					fail(404, "not found")
				}
			}))
			d, err := NewDocker(Options{Host: "tcp://" + strings.TrimPrefix(srv.URL, "http://"), Network: "test", LabelPrefix: "test"})
			if err != nil {
				t.Fatal(err)
			}
			ctx := t.Context()
			connect := func() error {
				if hybrid {
					return d.RestoreHybrid(ctx, "overlay")
				}
				return d.EnableSwarm(ctx)
			}
			err = connect()
			if err == nil {
				t.Fatal("connected to a missing Swarm")
			}
			d.SuspendSwarm(hybrid, err)
			if d.Hybrid() != hybrid || !errors.Is(d.SwarmError(), ErrSwarmUnavailable) || !strings.Contains(d.SwarmError().Error(), "not a swarm manager") {
				t.Fatalf("state: hybrid %v, %v", d.Hybrid(), d.SwarmError())
			}

			check := func(what string, err error) {
				t.Helper()
				if !errors.Is(err, ErrSwarmUnavailable) || errors.Is(err, ErrNotFound) {
					t.Errorf("hybrid %v, %s: %s = %v", hybrid, reach, what, err)
				}
			}
			_, err = d.InspectContainer(ctx, "swarm-db-test")
			check("inspect service", err)
			check("remove service", d.RemoveContainer(ctx, "swarm-db-test", true))
			check("start service", d.StartContainer(ctx, "swarm-db-test"))
			_, err = d.ListContainers(ctx)
			check("list", err)
			if _, err := d.ListLocalContainers(ctx); err != nil {
				t.Errorf("hybrid %v, %s: list local = %v", hybrid, reach, err)
			}
			for _, spec := range []ContainerSpec{
				{Name: "swarm-db-test", Kind: KindDatabase, Replicas: 1},
				{Name: "db-test", Kind: KindDatabase},
				{Name: "app-test", Kind: KindApp},
				{Name: "agent-test", Kind: KindAgent},
				{Name: "gate", Kind: KindService, ProjectNetwork: "ABC"},
			} {
				spec.Image, spec.ResourceID = "nginx:1", "test"
				_, err = d.CreateContainer(ctx, spec)
				check("create "+spec.Name, err)
			}
			if err := d.EnsureNetwork(ctx); (err == nil) != hybrid {
				t.Errorf("hybrid %v: EnsureNetwork = %v", hybrid, err)
			}
			// The proxy must be able to start for everything that needs no Swarm.
			if err := d.RestoreProjectNetworks(ctx); err != nil {
				t.Errorf("project networks: %v", err)
			}

			back.Store(true)
			if err := connect(); err != nil {
				t.Fatalf("recovery: %v", err)
			}
			if d.SwarmRepair() == nil {
				t.Error("Swarm is back, but nothing says the networks are not repaired yet")
			}
			if d.SwarmError() != nil || d.Hybrid() != hybrid {
				t.Fatalf("after recovery: hybrid %v, %v", d.Hybrid(), d.SwarmError())
			}
			if err := d.ReattachOverlay(ctx); err != nil {
				t.Errorf("reattach: %v", err)
			}
			if _, err := d.InspectContainer(ctx, "swarm-db-test"); !errors.Is(err, ErrNotFound) {
				t.Errorf("a missing service after recovery = %v", err)
			}
			d.Close()
			srv.Close()
		}
	}
}

// A container started while Swarm was unavailable has no overlay endpoint: recovery adds it.
func TestReattachOverlay(t *testing.T) {
	var connected []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		enc := json.NewEncoder(w)
		nets := func(names ...string) map[string]any {
			out := map[string]any{}
			for _, n := range names {
				out[n] = map[string]string{"NetworkID": map[string]string{"test": "bridge", "test-swarm": "overlay"}[n], "IPAddress": "172.18.0.3"}
			}
			return map[string]any{"Networks": out}
		}
		item := func(id, state string) map[string]any {
			return map[string]any{"Id": id, "Names": []string{"/" + id}, "State": state, "Labels": map[string]string{"test.managed": "true", "test.kind": "app"}}
		}
		path := r.URL.Path
		switch {
		case strings.HasSuffix(path, "/_ping"):
			w.Header().Set("API-Version", "1.52")
		case strings.HasSuffix(path, "/containers/json"):
			enc.Encode([]any{item("new", "running"), item("old", "running"), item("stopped", "exited")})
		case strings.HasSuffix(path, "/services"):
			enc.Encode([]swarm.Service{})
		case strings.HasSuffix(path, "/containers/new/json"):
			enc.Encode(map[string]any{"Id": "new", "NetworkSettings": nets("test")})
		case strings.HasSuffix(path, "/containers/old/json"):
			enc.Encode(map[string]any{"Id": "old", "NetworkSettings": nets("test", "test-swarm")})
		case strings.HasSuffix(path, "/networks/overlay/connect"):
			var in struct{ Container string }
			json.NewDecoder(r.Body).Decode(&in)
			connected = append(connected, in.Container)
		default:
			t.Errorf("unexpected %s %s", r.Method, path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	d, err := NewDocker(Options{Host: "tcp://" + strings.TrimPrefix(srv.URL, "http://"), Network: "test", LabelPrefix: "test"})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	d.swarm.Store(&cluster{manager: "node1", network: "overlay", hybrid: true})
	if err := d.ReattachOverlay(t.Context()); err != nil || strings.Join(connected, ",") != "new" {
		t.Fatalf("connected %v: %v", connected, err)
	}
}
