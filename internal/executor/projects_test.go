package executor

import (
	"context"
	"testing"
	"time"

	"github.com/moby/moby/client"
)

func TestDockerProjectIsolation(t *testing.T) {
	d := newTestDocker(t)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	if err := d.EnsureNetwork(ctx); err != nil {
		t.Fatal(err)
	}
	if err := d.PullImage(ctx, testImage, nil, nil); err != nil {
		t.Fatal(err)
	}
	var ids []string
	defer func() {
		for _, id := range ids {
			_ = d.RemoveContainer(ctx, id, true)
		}
		for _, key := range []string{"A", "B"} {
			if err := d.RemoveProjectNetworks(ctx, key); err != nil {
				t.Error(err)
			}
		}
	}()
	launch := func(kind Kind, name, key string) string {
		t.Helper()
		resource := name
		if name == "s3" {
			resource = "object-store"
		}
		id, err := d.CreateContainer(ctx, ContainerSpec{Kind: kind, ResourceID: resource, Name: d.prefix + "-" + name, Image: testImage, ProjectNetwork: key, Aliases: []string{name}, Command: []string{"sh", "-c", "echo " + name + " >/tmp/index.html; exec httpd -h /tmp -f -p 8080"}})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
		if err = d.StartContainer(ctx, id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	d.panel = launch(KindService, "panel", "")
	d.proxy = launch(KindProxy, "proxy", "")
	launch(KindService, "s3", "")
	a := launch(KindApp, "frontend", "A")
	db := launch(KindDatabase, "main-db", "A")
	b := launch(KindApp, "other", "B")
	legacy := launch(KindApp, "legacy", "")
	c, err := d.InspectContainer(ctx, db)
	if err != nil || c.IP == "" {
		t.Fatalf("database address: %+v %v", c, err)
	}
	check := func(from, host string, want bool) {
		t.Helper()
		out, err := d.ExecOutput(ctx, from, Command{Args: []string{"sh", "-c", "if wget -T 2 -qO /dev/null http://" + host + ":8080/; then echo yes; else echo no; fi"}})
		if err != nil || (out == "yes\n") != want {
			t.Fatalf("connect to %s from %s, want %t: %q %v", host, from, want, out, err)
		}
	}
	launch(KindService, "mail", "")
	launch(KindService, "registry", "")
	launch(KindService, "powerdns", "")
	for _, from := range []string{a, b, legacy} {
		for suffix := range platformServices {
			check(from, suffix, true)
		}
	}
	check(a, "main-db", true)
	check(a, c.IP, true)
	check(b, "main-db", false)
	check(b, c.IP, false)
	check(legacy, c.IP, false)
	check(d.proxy, "frontend", true)
	check(d.panel, "other", true)
	adminer := launch(KindService, "adminer", "")
	if err := d.ConnectAdminer(ctx, "A"); err != nil {
		t.Fatal(err)
	}
	check(adminer, "main-db", true)
	check(adminer, "other", false)
	for id, key := range map[string]string{a: "A", db: "A", b: "B", legacy: ""} {
		r, err := d.cli.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
		if err != nil {
			t.Fatal(err)
		}
		nets := r.Container.NetworkSettings.Networks
		name := d.network
		if key != "" {
			name = d.projectName(key, false)
		}
		if len(nets) != 1 || nets[name] == nil {
			t.Fatalf("unexpected networks %v", nets)
		}
	}
	if err := d.RemoveContainer(ctx, d.proxy, true); err != nil {
		t.Fatal(err)
	}
	d.proxy = launch(KindProxy, "replacement", "")
	if err := d.RestoreProjectNetworks(ctx); err != nil {
		t.Fatal(err)
	}
	check(d.proxy, "frontend", true)
	check(d.proxy, "other", true)
	if err := d.RemoveContainer(ctx, b, true); err != nil {
		t.Fatal(err)
	}
	if err := d.RemoveProjectNetworks(ctx, "B"); err != nil {
		t.Fatal(err)
	}
	if nets, err := d.projectNetworks(ctx, "B"); err != nil || len(nets) != 0 {
		t.Fatalf("project B cleanup: %v %v", nets, err)
	}
	check(d.proxy, "frontend", true)
}

func TestLiveProjectMigration(t *testing.T) {
	d := newTestDocker(t)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	if err := d.EnsureNetwork(ctx); err != nil {
		t.Fatal(err)
	}
	if err := d.PullImage(ctx, testImage, nil, nil); err != nil {
		t.Fatal(err)
	}
	w := Workers{Manager: d}
	scope := NetworkScope{Project: "ABC", Apps: map[string]string{"one": "dep", "two": "dep"}}
	var ids []string
	defer func() {
		for _, id := range ids {
			_ = d.RemoveContainer(ctx, id, true)
		}
		if err := d.RemoveProjectNetworks(ctx, "ABC"); err != nil {
			t.Error(err)
		}
	}()
	for _, name := range []string{"one", "two", "outside"} {
		id, err := d.CreateContainer(ctx, ContainerSpec{Kind: KindApp, ResourceID: name, Name: d.prefix + "-" + name, Image: testImage, Aliases: []string{name}, Labels: map[string]string{"deployment": "dep"}, Command: []string{"sh", "-c", "echo ok >/tmp/index.html; exec httpd -h /tmp -f -p 8080"}})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
		if err := d.StartContainer(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	check := func(id string, ok bool) {
		t.Helper()
		out, err := d.ExecOutput(ctx, id, Command{Args: []string{"sh", "-c", "wget -T 2 -qO- http://two:8080/ || echo blocked"}})
		if err != nil || (out == "ok\n") != ok {
			t.Fatalf("connection: %q %v", out, err)
		}
	}
	initial, err := d.InspectContainer(ctx, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	commit := func(NetworkPlan) error { return nil }
	check(ids[0], true)
	for _, private := range []bool{true, false, true} {
		if plan, err := w.MigrateProject(ctx, scope, private, "", nil); err != nil || plan.Containers != 2 {
			t.Fatalf("preview: %+v %v", plan, err)
		}
		if _, err := w.MigrateProject(ctx, scope, private, "", commit); err != nil {
			t.Fatal(err)
		}
		check(ids[0], true)
		check(ids[2], true)
		if _, err := w.MigrateProject(ctx, scope, private, "switch", func(NetworkPlan) error { return context.Canceled }); err == nil {
			t.Fatal("expected rollback")
		}
		check(ids[0], true)
		check(ids[2], true)
		if _, err := w.MigrateProject(ctx, scope, private, "switch", commit); err != nil {
			t.Fatal(err)
		}
		check(ids[0], true)
		check(ids[2], !private)
		c, err := d.InspectContainer(ctx, ids[0])
		if err != nil || !c.StartedAt.Equal(initial.StartedAt) || c.DualNetwork || (c.ProjectNetwork != "") != private {
			t.Fatalf("wrong endpoint or restarted: %+v %v", c, err)
		}
	}

	if err := d.StopContainer(ctx, ids[0], 0); err != nil {
		t.Fatal(err)
	}
	if err := d.StartContainer(ctx, ids[0]); err != nil {
		t.Fatal(err)
	}
	check(ids[0], true)
	c, err := d.InspectContainer(ctx, ids[0])
	if err != nil || c.DualNetwork || c.ProjectNetwork != "ABC" {
		t.Fatalf("wrong network after restart: %+v %v", c, err)
	}
}

// A container created on the private bridge must still start after the
// original bridge has been disconnected, even with immutable project labels.
func TestLiveDisableProjectNetwork(t *testing.T) {
	d := newTestDocker(t)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	if err := d.EnsureNetwork(ctx); err != nil {
		t.Fatal(err)
	}
	if err := d.PullImage(ctx, testImage, nil, nil); err != nil {
		t.Fatal(err)
	}
	defer d.RemoveProjectNetworks(ctx, "ABC")
	id, err := d.CreateContainer(ctx, ContainerSpec{Kind: KindDatabase, ResourceID: "XYZ", ProjectNetwork: "ABC", Name: d.prefix + "-db-xyz", Image: testImage, Command: []string{"sleep", "120"}})
	if err != nil {
		t.Fatal(err)
	}
	defer d.RemoveContainer(ctx, id, true)
	if err := d.StartContainer(ctx, id); err != nil {
		t.Fatal(err)
	}
	w := Workers{Manager: d}
	scope := NetworkScope{Project: "ABC", Databases: map[string]string{"XYZ": ""}}
	for _, phase := range []string{"", "switch"} {
		if _, err := w.MigrateProject(ctx, scope, false, phase, func(NetworkPlan) error { return nil }); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.StopContainer(ctx, id, 0); err != nil {
		t.Fatal(err)
	}
	if err := d.StartContainer(ctx, id); err != nil {
		t.Fatal(err)
	}
	c, err := d.InspectContainer(ctx, id)
	if err != nil || !c.Running || c.ProjectNetwork != "" || c.IP == "" {
		t.Fatalf("unexpected container after restart: %+v %v", c, err)
	}
}
