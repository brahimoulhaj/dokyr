package database

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"panel/internal/executor"
	"panel/internal/store"
)

// shareHost also tells whether the database was already running when it was connected.
type shareHost struct {
	*testHost
	running []bool
	// closes makes only disconnecting work: a network cannot be joined.
	closes bool
	// Moved are the containers a project migration put on another network, by name.
	Moved map[string]bool
}

func (h *shareHost) InspectContainer(ctx context.Context, name string) (executor.Container, error) {
	c, err := h.testHost.InspectContainer(ctx, name)
	c.Moved = h.Moved[name]
	return c, err
}

func (h *shareHost) VerifyDatabaseVolume(context.Context, string, bool) error { return nil }

func (h *shareHost) ShareDatabase(ctx context.Context, name, resource string, keys []string) error {
	if c, err := h.InspectContainer(ctx, name); err == nil {
		h.running = append(h.running, c.Running)
	}
	if h.closes && len(keys) > 0 {
		return errors.New("no such network")
	}
	return h.testHost.ShareDatabase(ctx, name, resource, keys)
}

func sharedService(t *testing.T) (*Service, *shareHost, store.Project) {
	svc, h, p := testService(t)
	host := &shareHost{testHost: h}
	svc.ex = host
	return svc, host, p
}

func ptr(s string) *string { return &s }

func (h *shareHost) visits(d store.DBInstance) []string { return h.Shared[ContainerName(d.ID)] }

func createOn(t *testing.T, svc *Service, p store.Project, name string, vpc *string) store.DBInstance {
	t.Helper()
	in := input(p, "postgres", "18")
	in.Name, in.VPC = name, vpc
	d, err := svc.Create(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	return d
}

func setShared(t *testing.T, svc *Service, d store.DBInstance, shared bool) {
	t.Helper()
	got, err := svc.SetShared(t.Context(), d.ID, shared)
	if err != nil || got.Shared != shared {
		t.Fatalf("shared %t = %+v, %v", shared, got, err)
	}
}

// The network of its project, the default, is as good as any private one to share from.
func TestShareFromProjectNetwork(t *testing.T) {
	svc, h, p := sharedService(t)
	ctx := t.Context()
	other, err := svc.st.CreateProject(ctx, "other", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.st.CreateApp(ctx, other.ID, store.AppInput{Name: "web"}); err != nil {
		t.Fatal(err)
	}
	d := createOn(t, svc, p, "main", nil)
	h.running = nil
	// Moved here by a project migration: Docker cannot tell its own network until it is made again.
	h.Moved = map[string]bool{ContainerName(d.ID): true}
	if _, err := svc.SetShared(ctx, d.ID, true); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "restart") {
		t.Fatalf("moved container: %v", err)
	}
	made := len(h.specs)
	if err := svc.Action(ctx, d.ID, "restart"); err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	if len(h.specs) != made+1 || h.specs[made].ProjectNetwork != p.ID {
		t.Fatalf("not made again: %d containers, was %d", len(h.specs), made)
	}
	h.Moved = nil
	setShared(t, svc, d, true)
	if got := h.visits(d); !slices.Contains(got, other.ID) {
		t.Fatalf("visits %v, want %s", got, other.ID)
	}
	setShared(t, svc, d, false)
	if got := h.visits(d); len(got) != 0 {
		t.Fatalf("still visits %v", got)
	}
}

func TestSharedReferences(t *testing.T) {
	svc, _, p := sharedService(t)
	ctx := t.Context()
	project := func(ctx context.Context, name string, private bool) store.Project {
		t.Helper()
		out, err := svc.st.CreateProjectWithNetwork(ctx, name, "", private)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	q, legacy := project(ctx, "other", true), project(ctx, "legacy", false)
	owner, err := svc.st.CreateUser(ctx, "o@example.com", "hash", "owner")
	if err != nil {
		t.Fatal(err)
	}
	org, err := svc.st.CreateOrganization(ctx, "Second", "second", owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	outside := project(store.WithOrg(ctx, org.ID), "outside", true)

	// resolve runs as a deployment does: with no organisation in its context.
	resolve := func(project store.Project, vpc *string) (string, error) {
		out, err := ResolveAppEnvironment(ctx, svc.st, store.App{ID: "app", ProjectID: project.ID, VPC: vpc}, map[string]string{"X": "${db.main.HOST}:${db.main.PORT}"})
		return out["X"], err
	}
	refused := func(project store.Project, vpc *string, want string) {
		t.Helper()
		if got, err := resolve(project, vpc); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("resolved %q, %v; want an error with %q", got, err, want)
		}
	}
	means := func(project store.Project, vpc *string, d store.DBInstance) {
		t.Helper()
		if got, err := resolve(project, vpc); err != nil || got != ContainerName(d.ID)+":5432" {
			t.Fatalf("resolved %q, %v; want %s", got, err, ContainerName(d.ID))
		}
	}

	d := createOn(t, svc, p, "main", ptr(""))
	for _, vpc := range []*string{nil, ptr(""), ptr("web")} {
		refused(q, vpc, "does not exist")
	}
	setShared(t, svc, d, true)
	for _, vpc := range []*string{nil, ptr(""), ptr("web")} {
		means(p, vpc, d)
		means(q, vpc, d)
		refused(outside, vpc, "does not exist")
	}
	// The shared Docker network of legacy projects is every team's.
	refused(legacy, nil, "server's shared network")
	means(legacy, ptr(""), d)

	// One on the app's own network wins, for the apps of that network only.
	near := createOn(t, svc, q, "main", ptr("web"))
	means(q, ptr("web"), near)
	means(p, ptr("web"), near)
	means(q, ptr(""), d)
	if err := CheckReference(ctx, svc.st, store.App{ProjectID: q.ID, VPC: ptr("web")}, d); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a hidden database can be picked: %v", err)
	}
	if err := CheckReference(ctx, svc.st, store.App{ProjectID: q.ID, VPC: ptr("")}, d); err != nil {
		t.Fatal(err)
	}

	// Two shared ones of the same name, as a panel from before the check may have.
	if err := svc.st.KeepDBInstanceShared(ctx, near.ID); err != nil {
		t.Fatal(err)
	}
	refused(q, ptr(""), "2 databases accessible from all projects are named main; rename all but one (${db.main.HOST})")
	means(q, ptr("web"), near)
	refused(outside, ptr("web"), "does not exist")
	setShared(t, svc, near, false)
	means(q, ptr(""), d)

	setShared(t, svc, d, false)
	refused(q, ptr(""), "does not exist")
}

func TestSharedNetworks(t *testing.T) {
	svc, h, p := sharedService(t)
	ctx := t.Context()
	q, err := svc.st.CreateProject(ctx, "other", "")
	if err != nil {
		t.Fatal(err)
	}
	app := func(project store.Project, name string, vpc *string) store.App {
		t.Helper()
		a, err := svc.st.CreateApp(ctx, project.ID, store.AppInput{Name: name, SourceType: store.SourceImage, Image: "nginx", Port: 80, VPC: vpc})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	key := func(a store.App, vpc *string) string {
		t.Helper()
		k, err := svc.st.WorkloadNetwork(ctx, a.ProjectID, a.ID, vpc)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	isolated, named, legacy := app(q, "one", ptr("")), app(p, "two", ptr("web")), app(q, "three", nil)
	want := []string{key(isolated, isolated.VPC), key(named, named.VPC), key(legacy, nil)}
	check := func(d store.DBInstance, want ...string) {
		t.Helper()
		slices.Sort(want)
		if got := h.visits(d); !slices.Equal(got, want) {
			t.Fatalf("database visits %v, want %v", got, want)
		}
	}

	d := createOn(t, svc, p, "main", ptr(""))
	check(d)
	setShared(t, svc, d, true)
	check(d, want...)

	// An app that is new, or going to another VPC, is found by the deployment; the network
	// it runs on until then is kept.
	extra := app(p, "four", ptr(""))
	if err := svc.st.StageAppVPC(ctx, named, ptr("next")); err != nil {
		t.Fatal(err)
	}
	if _, err := h.CreateContainer(ctx, executor.ContainerSpec{Name: "two-1", Image: "nginx", Kind: executor.KindApp, ResourceID: named.ID, ProjectNetwork: key(named, ptr("web"))}); err != nil {
		t.Fatal(err)
	}
	// A container that is no app of this team opens nothing.
	if _, err := h.CreateContainer(ctx, executor.ContainerSpec{Name: "stranger", Image: "nginx", Kind: executor.KindApp, ResourceID: "gone", ProjectNetwork: "STRANGER"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.ShareWith(ctx, q.ID); err != nil {
		t.Fatal(err)
	}
	moved := append(slices.Clone(want), key(extra, extra.VPC), key(named, ptr("next")))
	check(d, moved...)
	if err := h.RemoveContainer(ctx, "two-1", true); err != nil {
		t.Fatal(err)
	}
	if err := svc.ShareWith(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	moved = slices.DeleteFunc(moved, func(k string) bool { return k == key(named, ptr("web")) })
	check(d, moved...)

	// Stopped, then on another VPC: the new container is connected before it starts.
	for _, action := range []string{"stop", "start", "stop"} {
		if err := svc.Action(ctx, d.ID, action); err != nil {
			t.Fatal(err)
		}
		svc.Wait()
	}
	if _, err := svc.ConfigureStopped(ctx, d.ID, ptr("data"), nil); err != nil {
		t.Fatal(err)
	}
	check(d)
	h.running = nil
	if err := svc.Action(ctx, d.ID, "start"); err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	check(d, moved...)
	if len(h.running) == 0 || h.running[0] {
		t.Fatalf("connected after its start: %v", h.running)
	}

	// While shared it cannot become a Swarm service.
	if err := svc.Action(ctx, d.ID, "stop"); err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	swarm := true
	if _, err := svc.ConfigureStopped(ctx, d.ID, nil, &swarm); !errors.Is(err, ErrInvalid) {
		t.Fatalf("shared database moved to Swarm: %v", err)
	}

	// Closing works while stopped, and the store no longer lists it.
	setShared(t, svc, d, false)
	check(d)
	if has, err := svc.st.HasSharedDatabase(ctx, store.DefaultOrgID); err != nil || has {
		t.Fatalf("still shared: %t %v", has, err)
	}
}

func TestSharedFailures(t *testing.T) {
	svc, h, p := sharedService(t)
	ctx := t.Context()
	d := createOn(t, svc, p, "main", ptr(""))
	state := func() store.DBInstance {
		t.Helper()
		got, err := svc.st.GetDBInstance(ctx, d.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	// What could not be done is not shown as done, either way.
	app, err := svc.st.CreateApp(ctx, p.ID, store.AppInput{Name: "web", VPC: ptr("")})
	if err != nil {
		t.Fatal(err)
	}
	h.closes = true
	if _, err := svc.SetShared(ctx, d.ID, true); err == nil || state().Shared || state().Error != "" {
		t.Fatalf("opened without a network: %v", err)
	}
	h.closes = false
	// Nor as closed, when it may still be on a network it joined.
	h.ShareError = errors.New("docker is away")
	if _, err := svc.SetShared(ctx, d.ID, true); err == nil || !state().Shared || state().Error != sharedProblem {
		t.Fatalf("shown as closed: %v %+v", err, state())
	}
	h.ShareError = nil
	setShared(t, svc, d, false)
	if got := state(); got.Error != "" {
		t.Fatalf("still says %q", got.Error)
	}
	setShared(t, svc, d, true)

	// A deployment that cannot connect it says so on the database, and the next one repairs it.
	h.ShareError = errors.New("docker is away")
	if err := svc.ShareWith(ctx, app.ProjectID); err == nil || state().Error != sharedProblem {
		t.Fatalf("deployment hides the problem: %v %q", err, state().Error)
	}
	h.ShareError = nil
	if err := svc.ShareWith(ctx, app.ProjectID); err != nil || state().Error != "" {
		t.Fatalf("not repaired by a deployment: %v %q", err, state().Error)
	}

	// Another problem is kept, and so is the state of a database that is not running.
	if err := svc.st.SetDBInstanceState(ctx, d.ID, store.StateRunning, "running", "disk full"); err != nil {
		t.Fatal(err)
	}
	h.ShareError = errors.New("docker is away")
	if err := svc.ShareWith(ctx, app.ProjectID); err == nil || state().Error != "disk full" {
		t.Fatalf("overwrote a problem: %v %q", err, state().Error)
	}
	if err := svc.st.SetDBInstanceState(ctx, d.ID, store.StateRunning, "running", ""); err != nil {
		t.Fatal(err)
	}
	h.ShareError = errors.New("docker is away")
	if _, err := svc.SetShared(ctx, d.ID, false); err == nil || !state().Shared {
		t.Fatalf("closed while still connected: %v", err)
	}

	// A database that starts without all its networks runs, and says so until repaired.
	if err := svc.Action(ctx, d.ID, "restart"); err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	if got := state(); got.Status != "running" || got.Error != sharedProblem {
		t.Fatalf("restarted = %s %q", got.Status, got.Error)
	}
	if err := svc.Reconcile(ctx); err == nil {
		t.Fatal("reconcile hides the problem")
	}
	h.ShareError = nil
	if err := svc.Reconcile(ctx); err != nil || state().Error != "" {
		t.Fatalf("not repaired: %v %q", err, state().Error)
	}

	// Not on the server's shared network, a worker or Swarm.
	shared, err := svc.st.CreateProjectWithNetwork(ctx, "legacy", "", false)
	if err != nil {
		t.Fatal(err)
	}
	legacy := createOn(t, svc, shared, "old", nil)
	if _, err := svc.SetShared(ctx, legacy.ID, true); !errors.Is(err, ErrInvalid) {
		t.Fatalf("legacy network: %v", err)
	}
	if err := svc.st.SetDBInstanceShared(ctx, legacy.ID, true); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("store: %v", err)
	}
	for _, bad := range []store.DBInstance{{VPC: ptr(""), WorkerID: "w"}, {VPC: ptr(""), SwarmService: true}} {
		if err := shareable(bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%+v: %v", bad, err)
		}
	}

	if !svc.acquire(d.ID) {
		t.Fatal("busy")
	}
	if _, err := svc.SetShared(ctx, d.ID, false); !errors.Is(err, ErrBusy) {
		t.Fatalf("changed during an operation: %v", err)
	}
	svc.release(d.ID)
}
