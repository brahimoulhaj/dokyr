package proxy

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"panel/internal/executor/executortest"
)

// One hostname used twice must not stop the routing updates of every other app.
func TestApplySkipsDuplicateHostnames(t *testing.T) {
	var loaded string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/load" {
			raw, _ := io.ReadAll(r.Body)
			loaded = string(raw)
		}
	}))
	defer srv.Close()
	var logs bytes.Buffer
	dir := t.TempDir()
	path := func(id string) []Path {
		return []Path{{ID: id, AppID: id, Prefix: "/", Upstreams: []string{id + ":80"}}}
	}
	m, err := New(Options{
		Executor: executortest.New(), Log: slog.New(slog.NewTextHandler(&logs, nil)), Name: "p", Image: "caddy", Dir: dir,
		Admin: AdminTCP, AdminPort: srv.Listener.Addr().(*net.TCPAddr).Port, PanelUpstream: "dokyr:8080",
		Source: func(context.Context) (Config, error) {
			return Config{
				PanelDomain: "panel.example.com",
				Routes: []Route{
					{ID: "registry", Hosts: []string{"registry.example.com"}, Upstreams: []string{"registry:5000"}},
					{ID: "mail", Hosts: []string{"mail.example.com", "registry.example.com"}, HTTPOnly: []string{"registry.example.com"}},
				},
				Sites: []Site{
					{Host: "panel.example.com", RedirectTo: "example.com"},
					{Host: "mail.example.com", Paths: path("intruder")},
					{Host: "shop.example.com", Paths: path("shop")},
					{Host: "shop.example.com", Paths: path("second")},
					{Host: "both.example.com", Paths: path("both")},
					{Host: "both.example.com", RedirectTo: "example.com"},
				},
			}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Apply(t.Context()); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	for _, want := range []string{`"shop:80"`, `"registry:5000"`, `"mail.example.com"`, `"panel.example.com"`} {
		if !strings.Contains(loaded, want) {
			t.Errorf("configuration lacks %s", want)
		}
	}
	for _, bad := range []string{"intruder", "second", "https://example.com"} {
		if strings.Contains(loaded, bad) {
			t.Errorf("configuration serves the duplicate %s", bad)
		}
	}
	for _, host := range []string{"panel", "mail", "registry", "shop"} {
		if !strings.Contains(logs.String(), host+".example.com (") {
			t.Errorf("the log does not name %s.example.com: %s", host, logs.String())
		}
	}
	// A dropped redirect is not a route that is not served.
	if got := strings.Join(m.Unserved(), " "); got != "mail.example.com shop.example.com" {
		t.Errorf("unserved = %q", got)
	}
	if boot, err := os.ReadFile(filepath.Join(dir, "etc", "config.json")); err != nil || string(boot) != loaded {
		t.Errorf("boot file differs from the loaded configuration: %v", err)
	}
}
