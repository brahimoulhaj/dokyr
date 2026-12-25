package deploy

import (
	"context"
	"errors"
	"strings"
	"testing"

	"panel/internal/store"
)

// The shared databases are connected once the app's container, and so its network, exists,
// before it starts, and again when the old one is gone.
func TestDeployConnectsSharedDatabases(t *testing.T) {
	e := newEnv(t)
	var seen []string
	var fails error
	e.svc.opts.ShareDatabases = func(ctx context.Context, project string) error {
		if project != e.app.ProjectID {
			t.Errorf("project = %s", project)
		}
		list, err := e.ex.ListContainers(ctx)
		if err != nil {
			return err
		}
		states := []string{}
		for _, c := range list {
			states = append(states, c.State)
		}
		seen = append(seen, strings.Join(states, "+"))
		return fails
	}
	if dep := e.deploy(); dep.Status != store.DeploySucceeded {
		t.Fatalf("status = %s (%s)", dep.Status, dep.Error)
	}
	if got := strings.Join(seen, " "); got != "created running" {
		t.Fatalf("connected at %q", got)
	}
	// It is not this app's failure: the app may use no shared database at all.
	fails = errors.New("network trouble")
	if dep := e.deploy(); dep.Status != store.DeploySucceeded {
		t.Fatalf("status = %s (%s)", dep.Status, dep.Error)
	}
	if len(seen) != 4 || seen[3] != "running" {
		t.Fatalf("connected at %q", seen)
	}
}
