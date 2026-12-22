package proxy

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"panel/internal/executor/executortest"
)

// flakyNetworks fails to reconnect the proxy to the project networks a few times.
type flakyNetworks struct {
	*executortest.Fake
	calls, failures atomic.Int32
}

func (f *flakyNetworks) RestoreProjectNetworks(context.Context) error {
	if f.calls.Add(1) <= f.failures.Load() {
		return errors.New("network not ready")
	}
	return nil
}

// A healthy Caddy that did not get its networks and configuration is started again.
func TestSuperviseFinishesAFailedStart(t *testing.T) {
	var loads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/load" {
			loads.Add(1)
		}
	}))
	defer srv.Close()
	ex := &flakyNetworks{Fake: executortest.New()}
	ex.failures.Store(2)
	m, err := New(Options{
		Executor: ex, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Name: "p", Image: "caddy", Dir: t.TempDir(),
		Admin: AdminTCP, AdminPort: srv.Listener.Addr().(*net.TCPAddr).Port, PanelUpstream: "dokyr:8080",
		Source: func(context.Context) (Config, error) { return Config{}, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Start(t.Context()); err == nil || loads.Load() != 0 {
		t.Fatalf("Start = %v, %d loads", err, loads.Load())
	}
	if m.StartError() == nil {
		t.Error("StartError is nil after a failed start")
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { m.Supervise(ctx, 5*time.Millisecond); close(done) }()
	for deadline := time.Now().Add(10 * time.Second); loads.Load() == 0 && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond) // finished: no further start
	cancel()
	<-done
	if err := m.StartError(); err != nil {
		t.Errorf("StartError = %v after recovery", err)
	}
	if ex.calls.Load() != 3 || loads.Load() != 1 {
		t.Errorf("%d network attempts, %d loads; want 3 and 1", ex.calls.Load(), loads.Load())
	}
}
