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
