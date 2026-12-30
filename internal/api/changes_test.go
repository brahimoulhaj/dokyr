package api

import (
	"reflect"
	"testing"
	"time"

	"panel/internal/dockermetrics"
	"panel/internal/hostmetrics"
)

func wantEvent(t *testing.T, ch <-chan sseEvent, name string, data map[string]any) sseEvent {
	t.Helper()
	ev, ok := next(t, ch)
	if !ok || ev.name != name || (data != nil && !reflect.DeepEqual(ev.data, data)) {
		t.Fatalf("event = %+v (open %v), want %s %v", ev, ok, name, data)
	}
	return ev
}

func TestChangeStream(t *testing.T) {
	e := newEnv(t)
	e.must(401, "GET", "/api/changes", nil)
	e.signIn()
	tables := func(names ...any) map[string]any { return map[string]any{"tables": names} }
	missed := func(v bool) map[string]any { return map[string]any{"missed": v} }

	_, ch, cancel := e.stream("/api/changes", "")
	first := wantEvent(t, ch, "ready", missed(false))
	if first.id == "" {
		t.Fatal("the stream gives no position to come back with")
	}
	// Writes close together arrive as one event.
	project := e.must(201, "POST", "/api/projects", map[string]any{"name": "Shop"})["id"].(string)
	e.must(201, "POST", "/api/projects/"+project+"/apps", map[string]any{"name": "web", "image": "nginx", "port": 80})
	seen := wantEvent(t, ch, "change", nil)
	cancel()

	// A tab that was away hears what changed since, whether its browser reconnects or the
	// page opens the stream again.
	e.must(200, "PATCH", "/api/projects/"+project, map[string]any{"name": "Shop 2"})
	_, header, _ := e.stream("/api/changes", seen.id)
	if ev := wantEvent(t, header, "ready", missed(false)); ev.id != seen.id {
		t.Errorf("position moved to %q before the changes were sent", ev.id)
	}
	last := wantEvent(t, header, "change", tables("events", "projects"))
	_, address, _ := e.stream("/api/changes?after="+seen.id, "")
	wantEvent(t, address, "ready", missed(false))
	wantEvent(t, address, "change", tables("events", "projects"))

	// Up to date: nothing to repeat, so the next event is the next write.
	_, current, _ := e.stream("/api/changes", last.id)
	wantEvent(t, current, "ready", missed(false))
	e.must(201, "POST", "/api/tokens", map[string]any{"name": "ci"})
	wantEvent(t, current, "change", tables("api_tokens", "events"))

	// A position of another run of the panel says nothing about this one.
	_, restarted, _ := e.stream("/api/changes", "oldrun-3")
	wantEvent(t, restarted, "ready", missed(true))
}

func TestChangeStreamCarriesMetrics(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	now := time.Now().UTC()
	e.srv.SetHostMetrics(fakeHostMetrics{hostmetrics.Snapshot{CollectedAt: now, Hostname: "test-host"}})
	e.srv.SetDockerMetrics(fakeDockerMetrics{dockermetrics.Snapshot{CheckedAt: now, Online: true}})

	_, ch, _ := e.stream("/api/changes?host=1&docker=1", "")
	wantEvent(t, ch, "ready", nil)
	if ev := wantEvent(t, ch, "host", nil); ev.data["hostname"] != "test-host" {
		t.Errorf("host = %v", ev.data)
	}
	wantEvent(t, ch, "docker", nil)

	// Only what was asked for.
	_, docker, _ := e.stream("/api/changes?docker=1", "")
	wantEvent(t, docker, "ready", nil)
	wantEvent(t, docker, "docker", nil)
}
