package deploy

import (
	"context"
	"slices"
	"testing"

	"panel/internal/store"
)

// TestLocalImageFallback: a failed pull deploys the copy already on the server, only when
// the panel allows it and the copy is there.
func TestLocalImageFallback(t *testing.T) {
	e := newEnv(t)
	e.setImage("ghcr.io/acme/missing:1")
	if dep := e.deploy(); dep.Status != store.DeployFailed {
		t.Fatalf("no local copy: status = %s", dep.Status)
	}
	e.ex.Local = map[string]bool{"ghcr.io/acme/missing:1": true}
	if dep := e.deploy(); dep.Status != store.DeployFailed {
		t.Fatalf("fallback off: status = %s", dep.Status)
	}
	e.svc.opts.LocalImages = true
	if dep := e.deploy(); dep.Status != store.DeploySucceeded {
		t.Fatalf("fallback on: status = %s (%s)", dep.Status, dep.Error)
	}
}

// TestPortsAndAliases: the container publishes the app's ports and answers to its aliases
// next to its own name; an app with a port deploys by recreate.
func TestPortsAndAliases(t *testing.T) {
	e := newEnv(t)
	a, err := e.st.UpdateApp(context.Background(), e.app.ID, store.AppInput{Name: "web", Image: "nginx:1", Port: 80,
		Ports:   []store.AppPort{{HostPort: 2525, ContainerPort: 25, Protocol: "tcp"}},
		Aliases: []string{"srv-captain--web"}})
	if err != nil {
		t.Fatal(err)
	}
	e.app = a
	if a.Strategy() != store.StrategyRecreate {
		t.Fatalf("strategy = %s", a.Strategy())
	}
	if dep := e.deploy(); dep.Status != store.DeploySucceeded {
		t.Fatalf("status = %s (%s)", dep.Status, dep.Error)
	}
	spec := e.ex.Specs[len(e.ex.Specs)-1]
	if spec.ProjectNetwork != a.ProjectID {
		t.Fatal("missing project network")
	}
	if !slices.Equal(spec.Aliases, []string{AppHost(a.ID), "srv-captain--web"}) {
		t.Errorf("aliases = %v", spec.Aliases)
	}
	if len(spec.Ports) != 1 || spec.Ports[0].HostPort != 2525 || spec.Ports[0].ContainerPort != 25 || spec.Ports[0].Protocol != "tcp" {
		t.Errorf("ports = %+v", spec.Ports)
	}
}
