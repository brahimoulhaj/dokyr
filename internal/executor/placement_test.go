package executor

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestWorkerPlacement(t *testing.T) {
	manager := SwarmNode{ID: strings.Repeat("m", 25), Role: "manager", State: "ready", Availability: "active"}
	worker := SwarmNode{ID: strings.Repeat("w", 25), Role: "worker", State: "ready", Availability: "active"}
	nodes := []SwarmNode{manager, worker}
	pin := "worker:" + worker.ID
	p, err := Placement(nodes, pin, 1)
	if err != nil || len(p.Constraints) != 1 || p.Constraints[0] != "node.id=="+worker.ID {
		t.Fatalf("pin %v: %v", p, err)
	}
	p, err = Placement(nodes, "spread", 2)
	if err != nil || p.MaxReplicas != 1 || len(p.Constraints) != 0 {
		t.Fatalf("spread %v: %v", p, err)
	}
	for _, target := range []string{"worker:" + manager.ID, "worker:other", "spread", "unknown"} {
		if _, err := Placement(nodes, target, 3); !errors.Is(err, ErrNodeChanged) {
			t.Fatalf("accepted %s", target)
		}
	}
	for _, state := range []string{"pause", "drain", "down"} {
		nodes[1] = worker
		if state == "down" {
			nodes[1].State = state
		} else {
			nodes[1].Availability = state
		}
		for _, target := range []string{pin, "spread"} {
			if _, err := Placement(nodes, target, 2); !errors.Is(err, ErrNodeChanged) {
				t.Fatalf("accepted %s on %s", target, state)
			}
		}
	}
}

func TestPinnedImageUsesSameRepository(t *testing.T) {
	digest := "@sha256:" + strings.Repeat("a", 64)
	got, err := pinnedImage("nginx:alpine", []string{"other" + digest, "nginx" + digest})
	if err != nil || got != "docker.io/library/nginx"+digest {
		t.Fatalf("%q: %v", got, err)
	}
	if _, err := pinnedImage("nginx:alpine", []string{"fake/nginx" + digest}); err == nil {
		t.Fatal("accepted another repository")
	}
}

func TestServiceHostsTracksRequestedAndRunningTasks(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/_ping"):
			w.Header().Set("API-Version", "1.52")
		case strings.HasSuffix(r.URL.Path, "/services"):
			w.Write([]byte(`[{"ID":"live","Spec":{"Name":"swarm-app-live","Labels":{"test.kind":"app"}}}]`))
		case strings.HasSuffix(r.URL.Path, "/tasks"):
			w.Write([]byte(`[
 {"ServiceID":"live","NodeID":"a","DesiredState":"running","Status":{"State":"running"}},
 {"ServiceID":"live","NodeID":"b","DesiredState":"running","Status":{"State":"preparing"}},
 {"ServiceID":"live","NodeID":"c","DesiredState":"shutdown","Status":{"State":"running"}},
 {"ServiceID":"other","NodeID":"d","DesiredState":"running","Status":{"State":"running"}}
 ]`))
		default:
			t.Error(r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	d, err := NewDocker(Options{Host: "tcp://" + strings.TrimPrefix(server.URL, "http://"), LabelPrefix: "test"})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	placements, err := d.ServiceHosts(t.Context())
	p := placements["swarm-app-live"]
	if err != nil || len(placements) != 1 || !slices.Equal(p.Running, []string{"a"}) || !slices.Equal(p.Desired, []string{"a", "b"}) {
		t.Fatal(placements, err)
	}
}
