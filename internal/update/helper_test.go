package update

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/moby/moby/client"
)

const oldPanel = "0123456789abcdef"

// daemon is a Docker API with one panel container, and the calls that changed something.
type daemon struct {
	*httptest.Server
	name    string // the panel container's, which the helper also reaches it by
	addr    string // the panel's DOKYR_ADDR
	image   string
	mu      sync.Mutex
	calls   []string
	created map[string]json.RawMessage // the body of each container created, by name
}

func newDaemon(t *testing.T, name, addr, image string) *daemon {
	t.Helper()
	d := &daemon{name: name, addr: addr, image: image, created: map[string]json.RawMessage{}}
	d.Server = httptest.NewServer(http.HandlerFunc(d.serve))
	t.Cleanup(d.Close)
	return d
}

var apiVersion = regexp.MustCompile(`^/v[0-9.]+`)

func (d *daemon) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Api-Version", "1.48")
	path := apiVersion.ReplaceAllString(r.URL.Path, "")
	answer := func(code int, body any) {
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(body)
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		switch path {
		case "/_ping":
		case "/info":
			answer(200, map[string]any{})
		case "/containers/" + oldPanel + "/json":
			answer(200, map[string]any{
				"Id": oldPanel, "Name": "/" + d.name, "Image": "sha256:old",
				"Config":          map[string]any{"Image": d.image, "Env": []string{"FROM_IMAGE=1", "DOKYR_ADDR=" + d.addr}},
				"HostConfig":      map[string]any{"Binds": []string{"/data:/data"}},
				"NetworkSettings": map[string]any{"Networks": map[string]any{"dokyr": map[string]any{"Aliases": []string{"panel", oldPanel[:12]}}}},
			})
		case "/images/sha256:old/json":
			answer(200, map[string]any{"Id": "sha256:old", "RepoDigests": []string{"x@sha256:abc"}, "Config": map[string]any{"Env": []string{"FROM_IMAGE=1"}}})
		default:
			answer(404, map[string]string{"message": "no such object: " + path})
		}
		return
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	call := strings.TrimSpace(r.Method + " " + path + " " + r.URL.Query().Get("name"))
	d.calls = append(d.calls, call)
	switch path {
	case "/containers/create":
		body, _ := io.ReadAll(r.Body)
		d.created[r.URL.Query().Get("name")] = body
		answer(201, map[string]any{"Id": "new", "Warnings": []string{}})
	case "/images/create":
		d.calls[len(d.calls)-1] = "pull " + r.URL.Query().Get("fromImage") + ":" + r.URL.Query().Get("tag")
		answer(200, map[string]string{"status": "Pull complete"})
	default:
		w.WriteHeader(204)
	}
}

// panel answers the health check like a new panel does.
func panel(t *testing.T, status int) (addr string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/health" {
			status = http.StatusNotFound
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	return ":" + u.Port()
}

func dataDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("services:\n  dokyr:\n    image: r/dokyr:1.0.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func composeFile(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "compose.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestHelperSwapsThePanel(t *testing.T) {
	d := newDaemon(t, "127.0.0.1", panel(t, http.StatusOK), "r/dokyr:1.0.0")
	dir := dataDir(t)
	t.Setenv("DOCKER_HOST", "tcp://"+d.Listener.Addr().String())
	t.Cleanup(func() { signal.Reset(os.Interrupt, syscall.SIGTERM) })

	err := Helper(t.Context(), dir, []string{"--container", oldPanel, "--image", "r/dokyr:1.1.0", "--from", "r/dokyr:1.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"DELETE /containers/127.0.0.1-previous",
		"POST /containers/" + oldPanel + "/rename 127.0.0.1-previous",
		"POST /containers/" + oldPanel + "/stop",
		"POST /containers/create 127.0.0.1",
		"POST /containers/new/start",
		"DELETE /containers/" + oldPanel,
	}
	if !slices.Equal(d.calls, want) {
		t.Fatalf("calls:\n%s", strings.Join(d.calls, "\n"))
	}
	var created struct {
		Image      string
		Env        []string
		HostConfig struct{ Binds []string }
	}
	if err := json.Unmarshal(d.created["127.0.0.1"], &created); err != nil {
		t.Fatal(err)
	}
	if created.Image != "r/dokyr:1.1.0" || !slices.Equal(created.Env, []string{"DOKYR_ADDR=" + d.addr}) || !slices.Equal(created.HostConfig.Binds, []string{"/data:/data"}) {
		t.Fatalf("new panel = %+v", created)
	}
	if r := readResult(dir); r == nil || !r.OK || r.From != "r/dokyr:1.0.0" || r.To != "r/dokyr:1.1.0" {
		t.Fatalf("result = %+v", r)
	}
	if !strings.Contains(composeFile(t, dir), "image: r/dokyr:1.1.0") {
		t.Fatal("compose.yaml names the old image")
	}
	if log, _ := os.ReadFile(LogPath(dir)); !strings.Contains(string(log), "now running r/dokyr:1.1.0") {
		t.Fatalf("log = %s", log)
	}
}

func TestSwapGoesBackWhenTheNewPanelIsUnhealthy(t *testing.T) {
	d := newDaemon(t, "127.0.0.1", panel(t, http.StatusServiceUnavailable), "r/dokyr:1.0.0")
	dir := dataDir(t)
	docker, err := client.New(client.WithHost("tcp://" + d.Listener.Addr().String()))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err = Swap(t.Context(), SwapOptions{
		Docker: docker, DataDir: dir, Container: oldPanel, Image: "r/dokyr:1.1.0", From: "r/dokyr:1.0.0", Out: &out, HealthTimeout: 100 * time.Millisecond,
	})
	if err == nil || !strings.Contains(err.Error(), "new panel not healthy") {
		t.Fatalf("err = %v", err)
	}
	if want := []string{
		"DELETE /containers/new",
		"POST /containers/" + oldPanel + "/rename 127.0.0.1",
		"POST /containers/" + oldPanel + "/start",
	}; !slices.Equal(d.calls[len(d.calls)-3:], want) {
		t.Fatalf("calls:\n%s", strings.Join(d.calls, "\n"))
	}
	if r := readResult(dir); r == nil || r.OK || !strings.Contains(r.Error, "503") {
		t.Fatalf("result = %+v", r)
	}
	if !strings.Contains(composeFile(t, dir), "image: r/dokyr:1.0.0") {
		t.Fatal("compose.yaml names the image that failed")
	}
}

func TestHelperNeedsAContainerAndAnImage(t *testing.T) {
	for _, args := range [][]string{nil, {"--container", "x"}, {"--image", "x"}} {
		if err := Helper(t.Context(), t.TempDir(), args); err == nil {
			t.Errorf("Helper(%v) accepted", args)
		}
	}
}

func TestApplyStartsTheHelperOnTheRunningImage(t *testing.T) {
	registry := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"tags":["1.0.0","1.1.0","latest"]}`)
	}))
	t.Cleanup(registry.Close)
	repo := strings.TrimPrefix(registry.URL, "http://") + "/dokyr"
	d := newDaemon(t, "dokyr", ":8080", repo+":1.0.0")
	docker, err := client.New(client.WithHost("tcp://" + d.Listener.Addr().String()))
	if err != nil {
		t.Fatal(err)
	}
	busy := true
	s := New(Options{
		Docker: docker, DataDir: "/data", Version: "1.0.0", Hostname: oldPanel, Log: slog.New(slog.DiscardHandler),
		Busy:     func(context.Context) (bool, error) { return busy, nil },
		Registry: &Registry{Insecure: func(string) bool { return true }},
	})

	if err := s.Apply(t.Context()); !errors.Is(err, ErrNoUpdate) {
		t.Fatalf("before a check: %v", err)
	}
	if info := s.Check(t.Context()); !info.Available || info.Latest != "1.1.0" || info.LatestImage != repo+":1.1.0" {
		t.Fatalf("info = %+v", info)
	}
	if err := s.Apply(t.Context()); !errors.Is(err, ErrDeploying) || len(d.calls) != 0 {
		t.Fatalf("during a deployment: %v, %v", err, d.calls)
	}

	busy = false
	if err := s.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(d.calls, "pull "+repo+":1.1.0") {
		t.Fatalf("calls:\n%s", strings.Join(d.calls, "\n"))
	}
	var helper struct {
		Image string
		Cmd   []string
		Env   []string
	}
	if err := json.Unmarshal(d.created["dokyr-updater"], &helper); err != nil {
		t.Fatal(err)
	}
	if helper.Image != "sha256:old" || !slices.Equal(helper.Env, []string{"DOKYR_DATA_DIR=/data"}) ||
		!slices.Equal(helper.Cmd, []string{"update-apply", "--container", oldPanel, "--image", repo + ":1.1.0", "--from", repo + ":1.0.0"}) {
		t.Fatalf("helper = %+v", helper)
	}
	if err := s.Apply(t.Context()); !errors.Is(err, ErrBusy) {
		t.Fatalf("while the helper runs: %v", err)
	}
}

func TestAnAutomaticUpdateDoesNotRepeatAFailureAtOnce(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	failed := &Result{To: "r/dokyr:1.1.0", FinishedAt: now.Add(-time.Minute)}
	for _, tc := range []struct {
		name string
		info Info
		want bool
	}{
		{"no update yet", Info{LatestImage: "r/dokyr:1.1.0"}, false},
		{"just failed", Info{LatestImage: "r/dokyr:1.1.0", LastResult: failed}, true},
		{"a newer version", Info{LatestImage: "r/dokyr:1.2.0", LastResult: failed}, false},
		{"failed yesterday", Info{LatestImage: "r/dokyr:1.1.0", LastResult: &Result{To: failed.To, FinishedAt: now.Add(-25 * time.Hour)}}, false},
		{"succeeded", Info{LatestImage: "r/dokyr:1.1.0", LastResult: &Result{To: failed.To, OK: true, FinishedAt: failed.FinishedAt}}, false},
	} {
		if got := failedRecently(tc.info, now); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}
