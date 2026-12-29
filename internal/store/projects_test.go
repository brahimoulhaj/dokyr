package store

import (
	"context"
	"errors"
	"testing"
)

func TestProjectsAppsDomains(t *testing.T) {
	s, ctx := open(t), context.Background()

	p, err := s.CreateProject(ctx, "Shop", "the shop")
	if err != nil || p.ID == "" || p.AppCount != 0 || p.CreatedAt.IsZero() {
		t.Fatalf("create project = %+v, %v", p, err)
	}
	if _, err := s.CreateProject(ctx, "shop", ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate project name (case-insensitive) = %v", err)
	}
	if _, err := s.GetProject(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing project = %v", err)
	}

	in := AppInput{Name: "web", Image: "nginx:1.27", Port: 80, CPULimit: 0.5, MemoryMB: 128}
	a, err := s.CreateApp(ctx, p.ID, in)
	if err != nil || a.SourceType != "image" || a.DesiredState != StateStopped || a.CurrentDeploymentID != "" || a.CPULimit != 0.5 {
		t.Fatalf("create app = %+v, %v", a, err)
	}
	if _, err := s.CreateApp(ctx, p.ID, in); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate app name in project = %v", err)
	}
	if _, err := s.CreateApp(ctx, "missing", in); !errors.Is(err, ErrNotFound) {
		t.Fatalf("app in missing project = %v", err)
	}
	p2, _ := s.CreateProject(ctx, "Blog", "")
	_, err = s.CreateApp(ctx, p2.ID, in) // same name, other project
	if err != nil {
		t.Fatalf("same app name in another project: %v", err)
	}
	if ok, _ := s.AppExists(ctx, a.ID); !ok {
		t.Error("AppExists = false")
	}
	if got, _ := s.GetProject(ctx, p.ID); got.AppCount != 1 {
		t.Errorf("app count = %d", got.AppCount)
	}
	if list, _ := s.ListProjects(ctx); len(list) != 2 || list[0].Name != "Blog" {
		t.Errorf("projects = %+v", list)
	}

	in.Image, in.Port = "nginx:1.28", 8080
	if a, err = s.UpdateApp(ctx, a.ID, in); err != nil || a.Image != "nginx:1.28" || a.Port != 8080 {
		t.Fatalf("update app = %+v, %v", a, err)
	}

	// Routes send paths of a hostname to apps.
	if _, err := s.CreateRoute(ctx, RouteInput{Hostname: "shop.example.com", Path: "/", AppID: a.ID}); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.HostRouted(ctx, "shop.example.com"); !ok {
		t.Error("HostRouted = false")
	}
	upstream := func() string {
		sites, err := s.ProxySites(ctx)
		if err != nil || len(sites) != 1 || sites[0].Host != "shop.example.com" || len(sites[0].Paths) != 1 {
			t.Fatalf("sites = %+v, %v", sites, err)
		}
		return sites[0].Paths[0].Upstream
	}

	// No upstream until a deployment is current and the app is running.
	if got := upstream(); got != "" {
		t.Fatalf("upstream before deploy = %q", got)
	}
	dep, err := s.CreateDeployment(ctx, a.ID, "manual", a.Image, a.Port, func(id string) string { return "deployments/" + id + ".log" })
	if err != nil || dep.Status != DeployQueued || dep.LogPath != "deployments/"+dep.ID+".log" || !dep.StartedAt.IsZero() {
		t.Fatalf("create deployment = %+v, %v", dep, err)
	}
	if err := s.MarkDeploymentRunning(ctx, dep.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDeploymentContainer(ctx, dep.ID, "cid", "app-web-1"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAppCurrentDeployment(ctx, a.ID, dep.ID, StateRunning); err != nil {
		t.Fatal(err)
	}
	if got := upstream(); got != "app-web-1:8080" {
		t.Fatalf("route upstream = %q", got)
	}
	// The route keeps dialling the deployed port even after the setting changes.
	in.Port = 9090
	if _, err := s.UpdateApp(ctx, a.ID, in); err != nil {
		t.Fatal(err)
	}
	if got := upstream(); got != "app-web-1:8080" {
		t.Fatalf("route followed an undeployed port change: %q", got)
	}
	if err := s.SetAppDesiredState(ctx, a.ID, StateStopped); err != nil {
		t.Fatal(err)
	}
	if got := upstream(); got != "" {
		t.Fatalf("stopped app still has upstream %q", got)
	}

	if err := s.FinishDeployment(ctx, dep.ID, DeploySucceeded, ""); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetDeployment(ctx, dep.ID)
	if got.Status != DeploySucceeded || got.StartedAt.IsZero() || got.FinishedAt.IsZero() || got.Port != 8080 {
		t.Fatalf("finished deployment = %+v", got)
	}

	// Unfinished attempts are listed for a restart and can be queued again, counting starts;
	// finished ones are left alone.
	open1, _ := s.CreateDeployment(ctx, a.ID, "manual", a.Image, a.Port, func(string) string { return "" })
	if err := s.MarkDeploymentRunning(ctx, open1.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDeploymentContainer(ctx, open1.ID, "c1", "app-web-2"); err != nil {
		t.Fatal(err)
	}
	if list, err := s.ListUnfinishedDeployments(ctx); err != nil || len(list) != 1 || list[0].ID != open1.ID || list[0].Attempts != 1 {
		t.Fatalf("unfinished = %+v, %v", list, err)
	}
	if err := s.RequeueDeployment(ctx, open1.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetDeployment(ctx, open1.ID); got.Status != DeployQueued || got.ContainerName != "" || got.Attempts != 1 {
		t.Fatalf("requeued deployment = %+v", got)
	}
	if err := s.RequeueDeployment(ctx, dep.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("requeue of a finished deployment = %v", err)
	}
	if list, _ := s.ListDeployments(ctx, a.ID, 10); len(list) != 2 || list[0].ID != open1.ID {
		t.Fatalf("deployments newest first = %+v", list)
	}

	// Deleting: a project with apps is refused; an app takes its routes and deployments along.
	if err := s.DeleteProject(ctx, p.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("delete project with apps = %v", err)
	}
	if err := s.DeleteApp(ctx, a.ID); err != nil {
		t.Fatalf("delete app: %v", err)
	}
	if _, err := s.GetDeployment(ctx, dep.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deployment survived its app: %v", err)
	}
	if routes, _ := s.AppRoutes(ctx, a.ID); len(routes) != 0 {
		t.Error("a route survived its app")
	}
	if ok, _ := s.HostRouted(ctx, "shop.example.com"); ok {
		t.Error("the hostname stayed routed without its app")
	}
	if err := s.DeleteProject(ctx, p.ID); err != nil {
		t.Fatalf("delete empty project: %v", err)
	}
	if err := s.DeleteProject(ctx, p.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete project twice = %v", err)
	}
}

func TestEvents(t *testing.T) {
	s, ctx := open(t), context.Background()
	u, _ := s.CreateUser(ctx, "owner@example.com", "hash", "owner")
	for _, e := range []Event{
		{UserID: u.ID, Actor: u.Email, Action: "project.create", TargetType: "project", TargetID: "p1", TargetName: "Shop"},
		{Actor: "system", Action: "deployment.succeeded", TargetType: "app", TargetID: "a1", TargetName: "web"},
	} {
		if err := s.AddEvent(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.ListEvents(ctx, 10)
	if err != nil || len(list) != 2 {
		t.Fatalf("events = %+v, %v", list, err)
	}
	var system, user Event
	for _, e := range list {
		if e.Actor == "system" {
			system = e
		} else {
			user = e
		}
	}
	if system.UserID != "" || user.UserID != u.ID || user.TargetName != "Shop" || user.CreatedAt.IsZero() {
		t.Fatalf("events = %+v", list)
	}
	if list, _ := s.ListEvents(ctx, 1); len(list) != 1 {
		t.Fatalf("limit ignored: %d", len(list))
	}
}

func TestAppEnvironmentRoundTrip(t *testing.T) {
	s, ctx := open(t), context.Background()
	p, err := s.CreateProject(ctx, "Environment", "")
	if err != nil {
		t.Fatal(err)
	}
	in := AppInput{Name: "web", Image: "nginx:1", Port: 80, Environment: map[string]string{"TOKEN": "secret=with#symbols", "EMPTY": "", "MULTILINE": "one\ntwo"}}
	a, err := s.CreateApp(ctx, p.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	a, err = s.GetApp(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range in.Environment {
		if a.Environment[k] != v {
			t.Fatalf("variable %s did not round-trip", k)
		}
	}
	in.Environment = map[string]string{"NEW": "value"}
	a, err = s.UpdateApp(ctx, a.ID, in)
	if err != nil || len(a.Environment) != 1 || a.Environment["NEW"] != "value" {
		t.Fatalf("replace: %v", err)
	}
	in.Environment = map[string]string{}
	a, err = s.UpdateApp(ctx, a.ID, in)
	if err != nil || len(a.Environment) != 0 {
		t.Fatalf("clear: %v", err)
	}
}

func TestVolumePlacement(t *testing.T) {
	s, ctx := open(t), context.Background()
	a := App{SourceType: SourceImage, Mounts: []AppMount{{Type: "volume", Source: "uploads"}}}
	if !a.WorkerEligible() {
		t.Fatal("named volume rejected")
	}
	if err := s.ClaimVolume(ctx, "uploads", "worker:a"); err != nil {
		t.Fatal(err)
	}
	if err := s.CheckHome(ctx, a, "worker:a"); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"standalone", "swarm", "worker:b"} {
		if s.CheckHome(ctx, a, target) == nil || s.ClaimVolume(ctx, "uploads", target) == nil {
			t.Fatalf("allowed move to %s", target)
		}
	}
	a.Mounts[0].Type = "bind"
	if a.WorkerEligible() {
		t.Fatal("worker accepted bind mount")
	}
}

func TestMoveApp(t *testing.T) {
	s, ctx := open(t), context.Background()
	shop, _ := s.CreateProject(ctx, "Shop", "")
	blog, _ := s.CreateProject(ctx, "Blog", "")
	legacy, _ := s.CreateProjectWithNetwork(ctx, "Legacy", "", false)
	old, _ := s.CreateProjectWithNetwork(ctx, "Old", "", false)
	a, err := s.CreateApp(ctx, shop.ID, AppInput{Name: "web", Image: "nginx:1", Port: 80, ImportSource: "dokploy:application:id:1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateRoute(ctx, RouteInput{Hostname: "shop.example.com", Path: "/", AppID: a.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MoveApp(ctx, a.ID, "missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing project = %v", err)
	}
	// Never deployed: nothing runs on the old network.
	if a, err = s.MoveApp(ctx, a.ID, blog.ID); err != nil || a.ProjectID != blog.ID || a.DeployedConfig != "" {
		t.Fatalf("move = %+v, %v", a, err)
	}
	if from, _ := s.ImportedApps(ctx, shop.ID); from["dokploy:application:id:1"].ProjectID != blog.ID {
		t.Errorf("imported apps, asked from the old project = %+v", from)
	}
	if ok, _ := s.HostRouted(ctx, "shop.example.com"); !ok {
		t.Error("the route is gone")
	}
	if _, err := s.CreateApp(ctx, shop.ID, AppInput{Name: "web", Image: "nginx:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MoveApp(ctx, a.ID, shop.ID); !errors.Is(err, ErrConflict) {
		t.Errorf("name taken in the project = %v", err)
	}

	dep, err := s.CreateDeployment(ctx, a.ID, "manual", "nginx:1", 80, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.MoveApp(ctx, a.ID, legacy.ID); !errors.Is(err, ErrAppBusy) {
		t.Errorf("while deploying = %v", err)
	}
	if err := s.FinishDeployment(ctx, dep.ID, "succeeded", ""); err != nil {
		t.Fatal(err)
	}
	set := func(config string) {
		t.Helper()
		if err := errors.Join(s.SetAppCurrentDeployment(ctx, a.ID, dep.ID, StateRunning), s.SetAppDeployedConfig(ctx, a.ID, config)); err != nil {
			t.Fatal(err)
		}
	}
	set("config")
	// Never from a private network onto the one every team is on, not even with another
	// network pending: that change can be cancelled.
	isolated, project := "", ProjectVPC
	for _, pending := range []*string{nil, &isolated} {
		if err := s.StageAppVPC(ctx, a, pending); err != nil {
			t.Fatal(err)
		}
		if _, err := s.MoveApp(ctx, a.ID, legacy.ID); !errors.Is(err, ErrSharedNetwork) {
			t.Errorf("onto the shared network = %v", err)
		}
		if a, err = s.GetApp(ctx, a.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SwitchAppNetwork(ctx, a, dep.ID, StateRunning, false); err != nil {
		t.Fatal(err)
	}
	a, _ = s.GetApp(ctx, a.ID)
	if err := s.StageAppVPC(ctx, a, &project); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MoveApp(ctx, a.ID, legacy.ID); !errors.Is(err, ErrSharedNetwork) {
		t.Errorf("on its way to a private network = %v", err)
	}
	a, _ = s.GetApp(ctx, a.ID)
	if err := s.StageAppVPC(ctx, a, nil); err != nil {
		t.Fatal(err)
	}
	if a, err = s.MoveApp(ctx, a.ID, legacy.ID); err != nil || a.VPC == nil || *a.VPC != "" {
		t.Fatalf("isolated = %+v, %v", a, err)
	}
	if err := s.StageAppVPC(ctx, a, &project); !errors.Is(err, ErrConflict) {
		t.Errorf("project network of a project without one = %v", err)
	}
	// Apps of projects from before private networks are on the shared one.
	if _, err := s.db.ExecContext(ctx, "UPDATE apps SET vpc=NULL WHERE id=?", a.ID); err != nil {
		t.Fatal(err)
	}
	// Both on the shared network, with no variable of the project: it works as it is.
	set("config")
	if a, err = s.MoveApp(ctx, a.ID, old.ID); err != nil || a.DeployedConfig != "config" {
		t.Errorf("on the shared network = %q, %v", a.DeployedConfig, err)
	}
}
