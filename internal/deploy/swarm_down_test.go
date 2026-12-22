package deploy

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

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

func (d downSwarm) ListContainers(context.Context) ([]executor.Container, error) {
	return nil, errSwarmDown
}

func (d downSwarm) ListLocalContainers(ctx context.Context) ([]executor.Container, error) {
	return d.Fake.ListContainers(ctx)
}

// slowSwarm removes a service, but cannot confirm that its containers stopped.
type slowSwarm struct{ *executortest.Fake }

func (s slowSwarm) StopContainer(ctx context.Context, id string, grace time.Duration) error {
	if strings.HasPrefix(id, "swarm-") {
		return errors.New("waiting for it to reach 0 replicas")
	}
	return s.Fake.StopContainer(ctx, id, grace)
}

// blindSwarm cannot list plain containers either.
type blindSwarm struct{ downSwarm }

func (blindSwarm) ListLocalContainers(context.Context) ([]executor.Container, error) {
	return nil, errors.New("docker is busy")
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

// Two containers must never write to one volume: the previous one starts again only when
// nothing of the interrupted deployment can still run.
func TestRecoverRestoresOnlyAfterCleanup(t *testing.T) {
	for _, tc := range []struct {
		name     string
		service  bool // the interrupted deployment had started a Swarm service
		removes  bool // Docker still removes services, as with a second manager
		stops    bool // and confirms that they stopped
		restored bool
	}{
		{"standalone", false, false, false, true},
		{"service that may run", true, false, false, false},
		{"service removed, still stopping", true, true, false, false},
		{"service stopped and removed", true, true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, ctx := newEnv(t), context.Background()
			e.useVolume()
			old := e.deploy()
			dep := e.leftOpen(e.app, 1, !tc.service)
			name := containerName(e.app.ID, dep.ID)
			if tc.service {
				name = "swarm-" + name
				if err := e.st.SetDeploymentContainer(ctx, dep.ID, name, name); err != nil {
					t.Fatal(err)
				}
			}
			// The crash: old stopped, new started, traffic not switched.
			if err := e.ex.StopContainer(ctx, old.ContainerName, 0); err != nil {
				t.Fatal(err)
			}
			if !tc.service {
				if err := e.ex.StartContainer(ctx, name); err != nil {
					t.Fatal(err)
				}
			}
			if !tc.removes {
				e.svc.opts.Executor = downSwarm{e.ex}
			} else if !tc.stops {
				e.svc.opts.Executor = slowSwarm{e.ex}
			}
			e.svc.opts.Hybrid = func() bool { return true }
			e.svc.opts.SwarmError = func() error { return errSwarmDown }
			if r, err := e.svc.Recover(ctx); err != nil || r.Failed != 1 || r.Resumed != 0 {
				t.Fatalf("Recover = %+v, %v", r, err)
			}
			if _, err := e.ex.InspectContainer(ctx, name); !errors.Is(err, executor.ErrNotFound) {
				t.Errorf("the interrupted container is still there: %v", err)
			}
			c, err := e.ex.InspectContainer(ctx, old.ContainerName)
			if err != nil || c.Running != tc.restored {
				t.Errorf("previous container running = %v, want %v (%v)", c.Running, tc.restored, err)
			}
			got, _ := e.st.GetDeployment(ctx, dep.ID)
			if got.Status != store.DeployFailed || strings.Contains(got.Error, "was not started") == tc.restored {
				t.Errorf("deployment = %s: %s", got.Status, got.Error)
			}
		})
	}
}

type unservedRouter struct{ *fakeRouter }

func (unservedRouter) Unserved() []string { return []string{"taken.example.test"} }

func TestDeployWarnsAboutUnservedHostname(t *testing.T) {
	e, ctx := newEnv(t), context.Background()
	for _, host := range []string{"taken.example.test", "free.example.test"} {
		if _, err := e.st.CreateRoute(ctx, store.RouteInput{Hostname: host, Path: "/", AppID: e.app.ID}); err != nil {
			t.Fatal(err)
		}
	}
	e.svc.opts.Router = unservedRouter{e.router}
	dep := e.deploy()
	log := e.log(dep)
	if dep.Status != store.DeploySucceeded || !strings.Contains(log, "taken.example.test is not served") || strings.Contains(log, "free.example.test is not") {
		t.Errorf("%s:\n%s", dep.Status, log)
	}
}

// A process taken out of the app's settings during the deployment still writes to the
// volume: the previous container waits until it is gone.
func TestRecoverRemovesProcessesNoLongerListed(t *testing.T) {
	for _, blind := range []bool{false, true} {
		e, ctx := newEnv(t), context.Background()
		e.useVolume()
		old := e.deploy()
		dep := e.leftOpen(e.app, 1, true)
		process := processContainerName(e.app.ID, dep.ID, "worker") // e.app has no processes
		id, err := e.ex.CreateContainer(ctx, executor.ContainerSpec{Name: process, Image: e.app.Image, Kind: executor.KindApp, ResourceID: e.app.ID,
			Labels: map[string]string{labelDeployment: dep.ID, labelProcess: "worker"}})
		if err != nil {
			t.Fatal(err)
		}
		if err := e.ex.StopContainer(ctx, old.ContainerName, 0); err != nil {
			t.Fatal(err)
		}
		if err := e.ex.StartContainer(ctx, id); err != nil {
			t.Fatal(err)
		}
		e.svc.opts.Executor = downSwarm{e.ex}
		if blind {
			e.svc.opts.Executor = blindSwarm{downSwarm{e.ex}}
		}
		e.svc.opts.Hybrid = func() bool { return true }
		e.svc.opts.SwarmError = func() error { return errSwarmDown }
		if r, err := e.svc.Recover(ctx); err != nil || r.Failed != 1 {
			t.Fatalf("Recover = %+v, %v", r, err)
		}
		_, err = e.ex.InspectContainer(ctx, process)
		if left := err == nil; left != blind {
			t.Errorf("blind %v: process left = %v (%v)", blind, left, err)
		}
		c, err := e.ex.InspectContainer(ctx, old.ContainerName)
		if err != nil || c.Running == blind {
			t.Errorf("blind %v: previous container running = %v (%v)", blind, c.Running, err)
		}
		got, _ := e.st.GetDeployment(ctx, dep.ID)
		if strings.Contains(got.Error, "was not started") != blind {
			t.Errorf("blind %v: %s", blind, got.Error)
		}
	}
}

// A failed deployment starts the previous container only when its own service has stopped.
func TestRemoveFailedConfirmsTheStop(t *testing.T) {
	e, ctx := newEnv(t), context.Background()
	for _, tc := range []struct {
		name          string
		ex            executor.Executor
		restore, gone bool
	}{
		{"stopped", e.ex, true, true},
		{"still stopping", slowSwarm{e.ex}, true, false},
		{"nothing to restore", slowSwarm{e.ex}, false, true},
		{"cannot be removed", downSwarm{e.ex}, true, false},
	} {
		id, err := e.ex.CreateContainer(ctx, executor.ContainerSpec{Name: "swarm-app-" + strings.ReplaceAll(tc.name, " ", "-")})
		if err != nil {
			t.Fatal(err)
		}
		c, _ := e.ex.InspectContainer(ctx, id)
		e.svc.opts.Executor = tc.ex
		if gone := e.svc.removeFailed(ctx, []string{"", c.Name}, tc.restore); gone != tc.gone {
			t.Errorf("%s: gone = %v, want %v", tc.name, gone, tc.gone)
		}
		if _, err := e.ex.InspectContainer(ctx, id); (err != nil) != tc.gone {
			t.Errorf("%s: a service is kept until it has stopped: %v", tc.name, err)
		}
	}
}

// A container that may still run keeps the previous one stopped, and the deployment says so.
func TestFailedDeployKeepsOldStoppedWhenUnsure(t *testing.T) {
	e, ctx := newEnv(t), context.Background()
	e.useVolume()
	old := e.deploy()
	e.svc.opts.Executor = stuckContainers{e.ex}
	e.setImageKeepMounts("crasher:1")
	e.ex.CrashOnStart["crasher:1"] = true
	dep := e.deploy()
	c, err := e.ex.InspectContainer(ctx, old.ContainerName)
	if err != nil || c.Running || dep.Status != store.DeployFailed || !strings.Contains(dep.Error, "was not started") {
		t.Errorf("previous container running = %v (%v), deployment %s: %s", c.Running, err, dep.Status, dep.Error)
	}
}

type stuckContainers struct{ *executortest.Fake }

func (stuckContainers) RemoveContainer(context.Context, string, bool) error {
	return errors.New("removal is already in progress")
}

// The panel restarts again before it recorded that an interrupted service did not stop: the
// next recovery must still see the service, and start the old container only once it stopped.
func TestRecoverTwiceWaitsForTheService(t *testing.T) {
	for _, stops := range []bool{false, true} {
		e, ctx := newEnv(t), context.Background()
		e.useVolume()
		old := e.deploy()
		dep := e.leftOpen(e.app, e.svc.opts.MaxAttempts, false)
		name := "swarm-" + containerName(e.app.ID, dep.ID)
		if err := e.st.SetDeploymentContainer(ctx, dep.ID, name, name); err != nil {
			t.Fatal(err)
		}
		if _, err := e.ex.CreateContainer(ctx, executor.ContainerSpec{Name: name, Kind: executor.KindApp, ResourceID: e.app.ID}); err != nil {
			t.Fatal(err)
		}
		if err := e.ex.StartContainer(ctx, name); err != nil {
			t.Fatal(err)
		}
		if err := e.ex.StopContainer(ctx, old.ContainerName, 0); err != nil {
			t.Fatal(err)
		}
		e.svc.opts.Hybrid = func() bool { return true }
		app, err := e.st.GetApp(ctx, e.app.ID)
		if err != nil {
			t.Fatal(err)
		}
		if dep, err = e.st.GetDeployment(ctx, dep.ID); err != nil {
			t.Fatal(err)
		}

		// First recovery, cut short before it records the failure.
		e.svc.opts.Executor = slowSwarm{e.ex}
		if stopped, err := e.svc.removeInterrupted(ctx, app, dep); stopped || err == nil {
			t.Fatalf("first recovery: stopped = %v, %v", stopped, err)
		}
		if stops {
			e.svc.opts.Executor = e.ex
		}
		if r, err := e.svc.Recover(ctx); err != nil || r.Failed != 1 {
			t.Fatalf("Recover = %+v, %v", r, err)
		}
		c, err := e.ex.InspectContainer(ctx, old.ContainerName)
		if err != nil || c.Running != stops {
			t.Errorf("stops %v: previous container running = %v (%v)", stops, c.Running, err)
		}
		if _, err := e.ex.InspectContainer(ctx, name); (err == nil) == stops {
			t.Errorf("stops %v: interrupted service: %v", stops, err)
		}
		if got, _ := e.st.GetDeployment(ctx, dep.ID); strings.Contains(got.Error, "was not started") == stops {
			t.Errorf("stops %v: %s", stops, got.Error)
		}
	}
}

// startingService lists the app's service as Swarm does while its last container stops.
type startingService struct{ *executortest.Fake }

func (s startingService) ListContainers(ctx context.Context) ([]executor.Container, error) {
	list, err := s.Fake.ListContainers(ctx)
	for i := range list {
		list[i].State, list[i].Running = "starting", false
	}
	return list, err
}

func TestStopOldIncludesStartingServices(t *testing.T) {
	e, ctx := newEnv(t), context.Background()
	old := e.deploy()
	e.svc.opts.Executor = startingService{e.ex}
	logw := e.svc.openLog(old)
	defer logw.close()
	if err := e.svc.stopOld(ctx, e.app, logw); err != nil {
		t.Fatal(err)
	}
	if c, err := e.ex.InspectContainer(ctx, old.ContainerName); err != nil || c.Running {
		t.Errorf("the service was left as it is: %+v, %v", c, err)
	}
}
