package deploy

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"panel/internal/executor"
	"panel/internal/executor/executortest"
	"panel/internal/store"
)

var errSwarmDown = fmt.Errorf("%w: two managers", executor.ErrSwarmUnavailable)

// downSwarm answers for services the way the Docker executor does without a manager.
type downSwarm struct{ *executortest.Fake }

func (d downSwarm) RemoveContainer(ctx context.Context, id string, force bool) error {
	if strings.HasPrefix(id, "swarm-") {
		return errSwarmDown
	}
	return d.Fake.RemoveContainer(ctx, id, force)
}

func (d downSwarm) InspectContainer(context.Context, string) (executor.Container, error) {
	return executor.Container{}, errSwarmDown
}

func TestDeployWhileSwarmIsDown(t *testing.T) {
	e, ctx := newEnv(t), context.Background()
	live := e.deploy()
	pulls := len(e.ex.Pulled)
	down := errSwarmDown
	e.svc.opts.SwarmError = func() error { return down }
	dep := e.deploy()
	if dep.Status != store.DeployFailed || !strings.Contains(dep.Error, "two managers") {
		t.Errorf("deployment = %s: %s", dep.Status, dep.Error)
	}
	if cs := e.containers(); len(cs) != 1 || cs[0].Name != live.ContainerName || !cs[0].Running || len(e.ex.Pulled) != pulls {
		t.Errorf("the live container was touched: %+v, pulls %d", cs, len(e.ex.Pulled)-pulls)
	}
	// An app that cannot be seen is not an app that is down: no alert.
	e.svc.opts.Executor = downSwarm{e.ex}
	e.svc.CheckHealth(ctx)
	if h, _ := e.svc.AppHealth(e.app.ID); h.Status != HealthUnknown || !strings.Contains(h.Reason, "two managers") {
		t.Errorf("health = %+v", h)
	}
	events, _ := e.st.ListEvents(ctx, 50)
	for _, ev := range events {
		if ev.Action == "app.health_failing" {
			t.Error("a health alert was sent")
		}
	}

	down = nil
	e.svc.opts.Executor = e.ex
	if dep := e.deploy(); dep.Status != store.DeploySucceeded {
		t.Errorf("after recovery = %s: %s", dep.Status, dep.Error)
	}
}

// The panel exits when Recover fails, so an unreachable service must not make it fail.
func TestRecoverWhileSwarmIsDown(t *testing.T) {
	e, ctx := newEnv(t), context.Background()
	dep := e.leftOpen(e.app, 1, true)
	e.svc.opts.Executor = downSwarm{e.ex}
	e.svc.opts.Hybrid = func() bool { return true }
	e.svc.opts.SwarmError = func() error { return errSwarmDown }
	r, err := e.svc.Recover(ctx)
	if err != nil || r.Failed != 1 || r.Resumed != 0 {
		t.Fatalf("Recover = %+v, %v", r, err)
	}
	got, err := e.st.GetDeployment(ctx, dep.ID)
	if err != nil || got.Status != store.DeployFailed || !strings.Contains(got.Error, "two managers") {
		t.Errorf("deployment = %+v, %v", got, err)
	}
	if err := e.svc.Restart(ctx, e.app.ID); errors.Is(err, ErrBusy) {
		t.Error("the app stayed locked")
	}
}
