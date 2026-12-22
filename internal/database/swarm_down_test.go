package database

import (
	"context"
	"fmt"
	"testing"

	"panel/internal/executor"
	"panel/internal/executor/executortest"
	"panel/internal/store"
)

type downHost struct{ *testHost }

func (h downHost) InspectContainer(context.Context, string) (executor.Container, error) {
	return executor.Container{}, fmt.Errorf("%w: no manager", executor.ErrSwarmUnavailable)
}

// A database the panel cannot see must not be created again on the same volume.
func TestRecoverLeavesUnreachableDatabases(t *testing.T) {
	svc, h, p := testService(t)
	ctx := context.Background()
	d, err := svc.Create(ctx, input(p, "postgres", "18"))
	if err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	created := len(h.specs)
	svc.ex = downHost{&testHost{Fake: executortest.New()}}
	if got := svc.Runtime(ctx, d.ID); got != "unavailable" {
		t.Fatalf("runtime = %q", got)
	}
	if err := svc.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	got, err := svc.st.GetDBInstance(ctx, d.ID)
	if err != nil || got.Status != "running" || got.DesiredState != store.StateRunning {
		t.Errorf("instance = %+v, %v", got, err)
	}
	if n := len(svc.ex.(downHost).specs); n != 0 || len(h.specs) != created {
		t.Errorf("%d containers created", n)
	}
}

// Startup cannot see the databases while Swarm is down, so their public ports wait for it.
func TestReconcileOpensPublicPorts(t *testing.T) {
	svc, h, p := testService(t)
	ctx := context.Background()
	svc.GateImage = func(context.Context) (string, error) { return "panel:test", nil }
	d, err := svc.Create(ctx, input(p, "postgres", "18"))
	if err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	if _, err := svc.SetPublicAccess(ctx, d.ID, 15432, ""); err != nil {
		t.Fatal(err)
	}
	if err := h.RemoveContainer(ctx, GateName(d.ID), true); err != nil {
		t.Fatal(err)
	}
	gate := func() bool {
		c, err := h.InspectContainer(ctx, GateName(d.ID))
		return err == nil && c.Running
	}
	svc.ex = downHost{h}
	if err := svc.Recover(ctx); err != nil || gate() {
		t.Fatalf("while Swarm is down: gate %v, %v", gate(), err)
	}
	if err := svc.Reconcile(ctx); err == nil {
		t.Error("a database that cannot be read counts as done")
	}
	svc.ex = h

	svc.GateImage = nil
	if err := svc.Reconcile(ctx); err == nil || gate() {
		t.Errorf("a gate that cannot open: gate %v, %v", gate(), err)
	}
	if got, _ := svc.st.GetDBInstance(ctx, d.ID); got.Error == "" {
		t.Error("the instance does not say why")
	}
	svc.GateImage = func(context.Context) (string, error) { return "panel:test", nil }
	if err := svc.Reconcile(ctx); err != nil || !gate() {
		t.Errorf("Swarm is back: gate %v, %v", gate(), err)
	}
	if got, _ := svc.st.GetDBInstance(ctx, d.ID); got.Error != "" {
		t.Errorf("the solved problem is still shown: %s", got.Error)
	}

	// What the owner stopped stays stopped.
	if err := svc.Action(ctx, d.ID, "stop"); err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	if err := svc.Reconcile(ctx); err != nil || gate() || svc.Runtime(ctx, d.ID) == "running" {
		t.Errorf("a stopped database: gate %v, %v", gate(), err)
	}
}
