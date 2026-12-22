package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"panel/internal/config"
	"panel/internal/executor"
	"panel/internal/proxy"
	"panel/internal/store"
)

func TestSwarmConnector(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/_ping") {
			w.Header().Set("API-Version", "1.52")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(503)
		io.WriteString(w, `{"message":"This node is not a swarm manager."}`)
	}))
	defer srv.Close()
	ex, err := executor.NewDocker(executor.Options{Host: "tcp://" + strings.TrimPrefix(srv.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	defer ex.Close()
	dir := t.TempDir()
	marker := filepath.Join(dir, "swarm-overlay")
	check := func(cfg config.Config, want string) {
		t.Helper()
		err := swarmConnector(cfg, ex)(t.Context())
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("connect = %v, want %q", err, want)
		}
	}
	check(config.Config{DataDir: dir}, "") // standalone
	check(config.Config{DataDir: dir, Swarm: true}, "enable swarm")
	if err := os.WriteFile(marker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	check(config.Config{DataDir: dir}, "missing hybrid overlay ID")
	if err := os.WriteFile(marker, []byte("overlay"), 0o600); err != nil {
		t.Fatal(err)
	}
	check(config.Config{DataDir: dir}, "restore hybrid network")

	// Suspended, a lost overlay file is no recovery: the retries must go on.
	ex.SuspendSwarm(true, errors.New("down"))
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	check(config.Config{DataDir: dir}, "swarm-overlay file is missing")
}

func TestRetrySwarm(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	calls := 0
	var seen []string
	retrySwarm(t.Context(), time.Millisecond, func(context.Context) error {
		if calls++; calls < 3 {
			return errors.New("two managers")
		}
		return nil
	}, func(err error) { seen = append(seen, err.Error()) }, log)
	if calls != 3 || len(seen) != 2 {
		t.Errorf("calls %d, failures %v", calls, seen)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	retrySwarm(ctx, time.Millisecond, func(context.Context) error { return errors.New("down") }, func(error) {}, log)
}

// The mail server keeps its hostname even when an older route claims it too.
func TestProxySourceMailHostFirst(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	p, err := st.CreateProject(ctx, "p", "")
	if err != nil {
		t.Fatal(err)
	}
	a, err := st.CreateApp(ctx, p.ID, store.AppInput{Name: "a", Image: "nginx:1", SourceType: store.SourceImage, Port: 80})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateRoute(ctx, store.RouteInput{Hostname: "mail.example.com", Path: "/", AppID: a.ID}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetMailServer(ctx, store.MailServerSettings{Enabled: true, Hostname: "mail.example.com", Webmail: true}); err != nil {
		t.Fatal(err)
	}
	cfg, err := proxySource(st, "r:5000", "s3:9000", "webmail:80")(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var first proxy.Site
	for _, s := range cfg.Sites {
		if s.Host == "mail.example.com" {
			first = s
			break
		}
	}
	if len(first.Paths) == 0 || first.Paths[0].ID != "webmail" {
		t.Errorf("first site on the mail hostname = %+v", first)
	}
}
