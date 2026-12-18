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
	const name = "swarm-app-test-123456"
	var service swarm.Service
	service.ID = "service-id"
	service.Version.Index = 7
	removed := false
	networkReady := false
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
		case strings.HasSuffix(path, "/tasks"):
			w.Write([]byte(`[
 {"DesiredState":"running","Status":{"State":"running"},"NetworksAttachments":[{"Network":{"ID":"overlay-id"},"Addresses":["10.0.0.3/24"]}]},
 {"DesiredState":"shutdown","Status":{"State":"running"}},
 {"DesiredState":"running","Status":{"State":"running"},"NetworksAttachments":[{"Network":{"ID":"overlay-id"},"Addresses":["10.0.0.4/24"]}]}
 ]`))
		case strings.HasSuffix(path, "/services/create"):
			if err := json.NewDecoder(r.Body).Decode(&service.Spec); err != nil {
				t.Error(err)
			}
			task := service.Spec.TaskTemplate
			if *service.Spec.Mode.Replicated.Replicas != 0 || task.Networks[0].Target != "overlay-id" || task.ContainerSpec.Labels["test.managed"] != "" || task.Resources.Limits.MemoryBytes != 64<<20 || task.Placement.Constraints[0] != "node.id==node1" {
				t.Error("incorrect initial service")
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
	id, err := d.CreateContainer(ctx, ContainerSpec{Name: name, Kind: KindApp, ResourceID: "test", Image: "nginx:1", MemoryMB: 64, Replicas: 2})
	if err != nil {
		t.Fatal(err)
	}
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
		if err != nil || c.Running != start || start && *service.Spec.Mode.Replicated.Replicas != 2 {
			t.Fatalf("state %+v: %v", c, err)
		}
	}
	targets, err := d.ProbeTargets(ctx, id)
	if err != nil || strings.Join(targets, ",") != "10.0.0.3,10.0.0.4" {
		t.Fatalf("probe targets %v: %v", targets, err)
	}
	if err = d.RemoveContainer(ctx, id, true); err != nil || !removed {
		t.Fatalf("remove: %v", err)
	}
}
