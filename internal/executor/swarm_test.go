package executor

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/swarm"
)

// Exercise the real SDK request formats without initializing Swarm on the test host.
func TestSwarmServiceLifecycle(t *testing.T) {
	t.Run("legacy", func(t *testing.T) { testServiceNetwork(t, "", "overlay-id", false, false) })
	t.Run("private", func(t *testing.T) { testServiceNetwork(t, "ABC", "private-id", false, false) })
	t.Run("transition", func(t *testing.T) { testServiceNetwork(t, "ABC", "private-id", true, false) })
	t.Run("database", func(t *testing.T) { testServiceNetwork(t, "ABC", "private-id", false, true) })
}

func testServiceNetwork(t *testing.T, project, target string, dual, database bool) {
	name := "swarm-app-test-123456"
	kind, n := KindApp, 2
	var mounts []Mount
	if database {
		name = "swarm-db-test"
		kind = KindDatabase
		n = 1
		mounts = []Mount{{Volume: "test-db-test-data", Target: "/data"}}
	}
	created := false
	limited := func(d *swarm.Driver) bool {
		return d != nil && d.Name == "json-file" && d.Options["max-size"] == "10m" && d.Options["max-file"] == "3"
	}
	var service swarm.Service
	service.ID = "service-id"
	service.Version.Index = 7
	removed := false
	networkReady := false
	stopping := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		enc := json.NewEncoder(w)
		path := r.URL.Path
		switch {
		case strings.HasSuffix(path, "/_ping"):
			w.Header().Set("API-Version", "1.52")
		case strings.HasSuffix(path, "/nodes"):
			enc.Encode([]map[string]any{{"ID": "node1", "ManagerStatus": map[string]bool{"Leader": true}}})
		case strings.HasSuffix(path, "/networks/test"):
			if r.URL.Query().Get("scope") != "swarm" {
				t.Error("expected manager network inspection")
			}
			if !networkReady {
				networkReady = true
				enc.Encode(map[string]any{"ID": "overlay-id"})
				return
			}
			enc.Encode(map[string]any{"ID": "overlay-id", "Driver": "overlay", "Attachable": true})
		case strings.HasSuffix(path, "/networks/test-project-abc-swarm"):
			if r.URL.Query().Get("scope") != "swarm" {
				t.Error("missing swarm scope")
			}
			if !created {
				w.WriteHeader(404)
				enc.Encode(map[string]string{"message": "not found"})
				return
			}
			enc.Encode(map[string]any{"ID": target, "Name": "test-project-abc-swarm", "Driver": "overlay", "Attachable": true, "Labels": map[string]string{"test.managed": "true", "test.project": project}})
		case strings.HasSuffix(path, "/networks/create"):
			var net struct {
				Name, Driver string
				Attachable   bool
				Labels       map[string]string
			}
			if err := json.NewDecoder(r.Body).Decode(&net); err != nil || net.Driver != "overlay" || !net.Attachable || net.Name != "test-project-abc-swarm" || net.Labels["test.project"] != project {
				t.Errorf("network: %+v %v", net, err)
			}
			created = true
			enc.Encode(map[string]string{"Id": target})
		case strings.HasSuffix(path, "/tasks") && *service.Spec.Mode.Replicated.Replicas == 0:
			// The service counts no running task any more, but one is still ending.
			if stopping++; stopping == 1 {
				w.Write([]byte(`[{"DesiredState":"shutdown","Status":{"State":"starting"}}]`))
				return
			}
			w.Write([]byte(`[{"DesiredState":"shutdown","Status":{"State":"shutdown"}}]`))
		case strings.HasSuffix(path, "/tasks"):
			w.Write([]byte(strings.ReplaceAll(`[
 {"DesiredState":"running","Status":{"State":"running"},"NetworksAttachments":[{"Network":{"ID":"overlay-id"},"Addresses":["10.0.0.3/24"]}]},
 {"DesiredState":"shutdown","Status":{"State":"running"}},
 {"DesiredState":"running","Status":{"State":"running"},"NetworksAttachments":[{"Network":{"ID":"overlay-id"},"Addresses":["10.0.0.4/24"]}]}
 ]`, "overlay-id", target)))
		case strings.HasSuffix(path, "/services/create"):
			if err := json.NewDecoder(r.Body).Decode(&service.Spec); err != nil {
				t.Error(err)
			}
			task := service.Spec.TaskTemplate
			if database && (len(task.ContainerSpec.Mounts) != 1 || task.ContainerSpec.Mounts[0].Source != "test-db-test-data" || task.ContainerSpec.StopGracePeriod == nil) {
				t.Error("database storage or stop grace missing")
			}
			want := 1
			if dual {
				want = 2
				if len(task.Networks) != 2 || task.Networks[1].Target != "overlay-id" {
					t.Error("missing shared overlay")
				}
			}
			if *service.Spec.Mode.Replicated.Replicas != 0 || len(task.Networks) != want || task.Networks[0].Target != target || task.ContainerSpec.Labels["test.managed"] != "" || task.Resources.Limits.MemoryBytes != 64<<20 || task.Placement.Constraints[0] != "node.id==node1" {
				t.Error("incorrect initial service")
			}
			if c := task.ContainerSpec; c.User != "1000:1000" || len(c.Groups) != 1 || c.Groups[0] != "988" {
				t.Errorf("service user = %q, groups = %v", c.User, c.Groups)
			}
			if !limited(task.LogDriver) {
				t.Errorf("service logs have no limit: %+v", task.LogDriver)
			}
			enc.Encode(map[string]string{"ID": service.ID})
		case strings.HasSuffix(path, "/services/"+name):
			enc.Encode(service)
		case strings.HasSuffix(path, "/services/service-id/update"):
			if service.Version.Index == 7 {
				service.Version.Index++
				service.Spec.Labels["new-label"] = "preserve"
				w.WriteHeader(http.StatusInternalServerError)
				enc.Encode(map[string]string{"message": "rpc error: code = Unknown desc = update out of sequence"})
				return
			}
			if r.URL.Query().Get("version") != "8" {
				t.Error("missing version")
			}
			if err := json.NewDecoder(r.Body).Decode(&service.Spec); err != nil {
				t.Error(err)
			}
			if service.Spec.Labels["new-label"] != "preserve" {
				t.Error("stale service specification")
			}
			enc.Encode(map[string]any{})
		case strings.HasSuffix(path, "/services"):
			n := *service.Spec.Mode.Replicated.Replicas
			service.ServiceStatus = &swarm.ServiceStatus{RunningTasks: n, DesiredTasks: n}
			enc.Encode([]swarm.Service{service})
		case r.Method == "DELETE" && strings.HasSuffix(path, "/services/service-id"):
			removed = true
		default:
			t.Errorf("unexpected %s %s", r.Method, path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	d, err := NewDocker(Options{Host: "tcp://" + strings.TrimPrefix(server.URL, "http://"), Network: "test", LabelPrefix: "test"})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ctx := t.Context()
	if err = d.EnableSwarm(ctx); err != nil {
		t.Fatal(err)
	}
	id, err := d.CreateContainer(ctx, ContainerSpec{DualNetwork: dual, ProjectNetwork: project, Name: name, Kind: kind, ResourceID: "test", Image: "nginx:1", MemoryMB: 64, Replicas: n, Mounts: mounts, User: "1000:1000", Groups: []string{"988"}})
	if err != nil {
		t.Fatal(err)
	}
	service.Spec.TaskTemplate.LogDriver = nil // a service from before the limit gets it on start
	for _, start := range []bool{true, false, true} {
		if start {
			err = d.StartContainer(ctx, id)
		} else {
			err = d.StopContainer(ctx, id, 0)
		}
		if err != nil {
			t.Fatal(err)
		}
		c, err := d.InspectContainer(ctx, id)
		if start && !limited(service.Spec.TaskTemplate.LogDriver) {
			t.Error("starting an old service did not limit its logs")
		}
		if err != nil || c.Running != start || start && int(*service.Spec.Mode.Replicated.Replicas) != n {
			t.Fatalf("state %+v: %v", c, err)
		}
	}
	if stopping != 2 {
		t.Errorf("the stop looked at the tasks %d times, want 2: it must wait for the last one", stopping)
	}
	if !database {
		targets, err := d.ProbeTargets(ctx, id)
		if err != nil || strings.Join(targets, ",") != "10.0.0.3,10.0.0.4" {
			t.Fatalf("probe targets %v: %v", targets, err)
		}
	}
	if err = d.RemoveContainer(ctx, id, true); err != nil || !removed {
		t.Fatalf("remove: %v", err)
	}
}
