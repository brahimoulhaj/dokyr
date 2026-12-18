package executor

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestHybridPreflightGuards(t *testing.T) {
	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"inactive", "foreign", "conflict", "resume"} {
		t.Run(state, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				enc := json.NewEncoder(w)
				if r.Method != "GET" && r.Method != "HEAD" {
					t.Errorf("unexpected mutation %s", r.URL.Path)
				}
				switch {
				case strings.HasSuffix(r.URL.Path, "/_ping"):
					w.Header().Set("API-Version", "1.52")
				case strings.HasSuffix(r.URL.Path, "/networks/test"):
					enc.Encode(map[string]string{"Id": "bridge-id", "Driver": "bridge"})
				case strings.HasSuffix(r.URL.Path, "/containers/test/json"):
					enc.Encode(map[string]any{"Id": host, "NetworkSettings": map[string]any{"Networks": map[string]any{"test": map[string]string{"IPAddress": "172.18.0.2"}}}})
				case strings.HasSuffix(r.URL.Path, "/containers/json"):
					enc.Encode([]any{map[string]any{"Id": "proxy", "State": "running", "Labels": map[string]string{"test.kind": "proxy"}, "NetworkSettings": map[string]any{"Networks": map[string]any{"test": map[string]string{"IPAddress": "172.18.0.3"}}}}})
				case strings.HasSuffix(r.URL.Path, "/info"):
					local := "inactive"
					if state == "foreign" || state == "resume" {
						local = "active"
					}
					enc.Encode(map[string]any{"Swarm": map[string]string{"LocalNodeState": local}})
				case strings.HasSuffix(r.URL.Path, "/swarm"):
					bridge := "bridge-id"
					if state == "foreign" {
						bridge = "someone-else"
					}
					enc.Encode(map[string]any{"Spec": map[string]any{"Labels": map[string]string{"test.bridge": bridge}}})
				case strings.HasSuffix(r.URL.Path, "/networks/test-swarm"):
					if state == "inactive" {
						w.WriteHeader(404)
						enc.Encode(map[string]string{"message": "not found"})
						return
					}
					enc.Encode(map[string]any{"Id": "overlay-id", "Driver": "overlay", "Attachable": true, "Labels": map[string]string{"test.bridge": "bridge-id"}})
				default:
					t.Error(r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			d, err := NewDocker(Options{Host: "tcp://" + strings.TrimPrefix(srv.URL, "http://"), Network: "test", LabelPrefix: "test"})
			if err != nil {
				t.Fatal(err)
			}
			defer d.Close()
			plan, err := d.CheckMigration(t.Context())
			if state == "foreign" || state == "conflict" {
				if err == nil {
					t.Fatal("accepted conflicting infrastructure")
				}
				return
			}
			if err != nil || plan.Resume != (state == "resume") || plan.Containers != 2 {
				t.Fatalf("preflight %+v: %v", plan, err)
			}
			failed := errors.New("disk full")
			backup := func() error { return failed }
			persist := func(string) error { t.Fatal("published incomplete migration"); return nil }
			if err := d.Migrate(t.Context(), "127.0.0.1", backup, persist); err == nil || errors.Is(err, failed) {
				t.Fatal("accepted loopback")
			}
			if err := d.Migrate(t.Context(), "10.1.2.3", backup, persist); !errors.Is(err, failed) || d.Hybrid() {
				t.Fatalf("snapshot failure: %v", err)
			}
		})
	}
}
