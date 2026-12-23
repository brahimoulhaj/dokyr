package services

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

	panelconfig "app/internal/config"
	"app/internal/executor"
	"app/internal/proxy"
	"app/internal/store"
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
	check := func(cfg panelconfig.Config, want string) {
		t.Helper()
		err := swarmConnector(cfg, ex)(t.Context())
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("connect = %v, want %q", err, want)
		}
	}
	check(panelconfig.Config{DataDir: dir}, "") // standalone
	check(panelconfig.Config{DataDir: dir, Swarm: true}, "enable swarm")
	if err := os.WriteFile(marker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	check(panelconfig.Config{DataDir: dir}, "missing hybrid overlay ID")
	if err := os.WriteFile(marker, []byte("overlay"), 0o600); err != nil {
		t.Fatal(err)
	}
	check(panelconfig.Config{DataDir: dir}, "restore hybrid network")

	// Suspended, a lost overlay file is no recovery: the retries must go on.
	ex.SuspendSwarm(true, errors.New("down"))
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	check(panelconfig.Config{DataDir: dir}, "swarm-overlay file is missing")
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

type repairFakes struct {
	overlay, databases, proxy []error // results of each attempt; none left: success
	starts                    int
	states                    []string
}

func next(list *[]error) error {
	if len(*list) == 0 {
		return nil
	}
	err := (*list)[0]
	*list = (*list)[1:]
	return err
}

func (f *repairFakes) ReattachOverlay(context.Context) error { return next(&f.overlay) }
func (f *repairFakes) Reconcile(context.Context) error       { return next(&f.databases) }
func (f *repairFakes) Start(context.Context) error           { f.starts++; return next(&f.proxy) }
func (f *repairFakes) StartError() error                     { return next(&f.proxy) }
func (f *repairFakes) SetSwarmRepair(err error) {
	state := ""
	if err != nil {
		state = strings.ReplaceAll(err.Error(), "\n", "+")
	}
	f.states = append(f.states, state)
}

// The warning in Settings goes only when both the containers and the proxy are back.
func TestRepairNetworks(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	web, db, net := errors.New("web"), errors.New("db"), errors.New("net")
	for _, tc := range []struct {
		overlay, databases, proxy []error
		want                      string
	}{
		{nil, nil, nil, ""},
		{[]error{web, web}, nil, nil, "reconnect containers: web,reconnect containers: web,"},
		{nil, nil, []error{net, net}, "net,net,"},
		{nil, []error{db, db}, nil, "db,db,"},
		{[]error{web}, nil, []error{net, net}, "reconnect containers: web+net,net,"},
	} {
		f := &repairFakes{overlay: tc.overlay, databases: tc.databases, proxy: tc.proxy}
		repairNetworks(t.Context(), time.Millisecond, f, f, f, log)
		if got := strings.Join(f.states, ","); got != tc.want || f.starts != 1 {
			t.Errorf("states %q after %d starts, want %q", got, f.starts, tc.want)
		}
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	f := &repairFakes{overlay: []error{ctx.Err()}}
	repairNetworks(ctx, time.Millisecond, f, f, f, log)
	if len(f.states) != 0 {
		t.Errorf("a shutdown changed the state: %q", f.states)
	}
}
