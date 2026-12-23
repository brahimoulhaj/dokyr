package executor

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/swarm"
)

func TestWorkerManagement(t *testing.T) {
	manager := strings.Repeat("m", 25)
	worker := strings.Repeat("w", 25)
	var n swarm.Node
	n.ID = worker
	n.Spec.Role = swarm.NodeRoleWorker
	n.Spec.Availability = swarm.NodeAvailabilityActive
	n.Spec.Labels = map[string]string{"zone": "west"}
	n.Version.Index = 7
	n.Description.Resources.NanoCPUs = 2000000000
	var leader swarm.Node
	leader.ID = manager
	leader.Spec.Role = swarm.NodeRoleManager
	leader.ManagerStatus = &swarm.ManagerStatus{Leader: true}
	updated := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		enc := json.NewEncoder(w)
		switch {
		case strings.HasSuffix(r.URL.Path, "/_ping"):
			w.Header().Set("API-Version", "1.52")
		case strings.HasSuffix(r.URL.Path, "/nodes"):
			if r.URL.Query().Get("filters") != "" {
				t.Error("inventory must include all nodes")
			}
			enc.Encode([]swarm.Node{n, leader})
		case strings.HasSuffix(r.URL.Path, "/networks/test"):
			enc.Encode(map[string]any{"ID": "net", "Driver": "overlay", "Attachable": true})
		case strings.HasSuffix(r.URL.Path, "/nodes/"+worker):
			enc.Encode(n)
		case strings.HasSuffix(r.URL.Path, "/nodes/"+worker+"/update"):
			var spec swarm.NodeSpec
			if err := json.NewDecoder(r.Body).Decode(&spec); err != nil {
				t.Error(err)
			}
			if updated || spec.Availability != "drain" || spec.Role != "worker" || spec.Labels["zone"] != "west" || r.URL.Query().Get("version") != "7" {
				t.Error("unexpected worker update")
			}
			updated = true
		default:
			t.Error(r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	d, err := NewDocker(Options{Host: "tcp://" + strings.TrimPrefix(server.URL, "http://"), Network: "test"})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ctx := t.Context()
	if err := d.EnableSwarm(ctx); err != nil || d.cluster().manager != manager {
		t.Fatalf("manager detection: %v", err)
	}
	nodes, err := d.SwarmNodes(ctx)
	if err != nil || len(nodes) != 2 || nodes[0].ID != manager || nodes[1].CPUs != 2 {
		t.Fatalf("nodes %v: %v", nodes, err)
	}
	for _, id := range []string{manager, "worker", worker} {
		if err := d.SetWorkerAvailability(ctx, id, "6", "drain"); !errors.Is(err, ErrNodeChanged) {
			t.Fatal(err)
		}
	}
	if err := d.SetWorkerAvailability(ctx, worker, "7", "drain"); err != nil || !updated {
		t.Fatalf("drain: %v", err)
	}
}
