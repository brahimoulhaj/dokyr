package executor

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/moby/moby/client"
)

// A shared database is reached from each network it visits, which stay apart, and it never
// keeps one of them from being removed.
func TestDockerSharedDatabase(t *testing.T) {
	d := newTestDocker(t)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	if err := d.EnsureNetwork(ctx); err != nil {
		t.Fatal(err)
	}
	if err := d.PullImage(ctx, testImage, nil, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		list, _ := d.ListContainers(ctx)
		for _, c := range list {
			_ = d.RemoveContainer(ctx, c.ID, true)
		}
		for _, key := range []string{"HOME", "A", "B"} {
			if err := d.RemoveProjectNetworks(ctx, key); err != nil {
				t.Error(err)
			}
		}
	})
	launch := func(kind Kind, name, key string) string {
		t.Helper()
		id, err := d.CreateContainer(ctx, ContainerSpec{Kind: kind, ResourceID: name, Name: d.prefix + "-" + name, Image: testImage, ProjectNetwork: key,
			Command: []string{"sh", "-c", "echo ok >/tmp/index.html; exec httpd -h /tmp -f -p 8080"}})
		if err != nil {
			t.Fatal(err)
		}
		if err := d.StartContainer(ctx, id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	dbName := d.prefix + "-db"
	db := launch(KindDatabase, "db", "HOME")
	a, b := launch(KindApp, "a", "A"), launch(KindApp, "b", "B")
	reach := func(from, host string, want bool) {
		t.Helper()
		out, err := d.ExecOutput(ctx, from, Command{Args: []string{"sh", "-c", "for i in 1 2 3; do if wget -T 1 -qO /dev/null http://" + host + ":8080/; then echo yes; exit; fi; done; echo no"}})
		if err != nil || (out == "yes\n") != want {
			t.Fatalf("connect to %s, want %t: %q %v", host, want, out, err)
		}
	}
	share := func(keys ...string) {
		t.Helper()
		if err := d.ShareDatabase(ctx, dbName, "db", keys); err != nil {
			t.Fatal(err)
		}
	}
	on := func(want ...string) {
		t.Helper()
		var got []string
		for _, key := range []string{"HOME", "A", "B"} {
			nets, err := d.projectNetworks(ctx, key)
			if err != nil {
				t.Fatal(err)
			}
			for _, n := range nets {
				if c, err := d.cli.ContainerInspect(ctx, db, client.ContainerInspectOptions{}); err == nil && c.Container.NetworkSettings.Networks[n.name] != nil {
					got = append(got, key)
				}
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("database on %v, want %v", got, want)
		}
	}

	reach(a, dbName, false)
	share("A", "B", "HOME", "NEVER-DEPLOYED")
	share("A", "B") // again: nothing to do
	on("HOME", "A", "B")
	reach(a, dbName, true)
	reach(b, dbName, true)
	reach(a, d.prefix+"-b", false)
	if nets, err := d.projectNetworks(ctx, "NEVER-DEPLOYED"); err != nil || len(nets) != 0 {
		t.Fatalf("created a network for an app that has none: %v %v", nets, err)
	}
	// Its own network is still the one it was made on, however many it visits.
	if c, err := d.InspectContainer(ctx, db); err != nil || c.ProjectNetwork != "HOME" {
		t.Fatalf("own network = %q %v", c.ProjectNetwork, err)
	}

	share("B")
	on("HOME", "B")
	reach(a, dbName, false)
	reach(b, dbName, true)

	// A network with an app on it is not removed, and its guest stays.
	if err := d.RemoveProjectNetworks(ctx, "B"); err == nil {
		t.Fatal("removed the network of a running app")
	}
	on("HOME", "B")
	reach(b, dbName, true)
	// Nor is the database's own network.
	if err := d.RemoveProjectNetworks(ctx, "HOME"); err == nil {
		t.Fatal("removed the database's own network")
	}

	// The app goes, then its network: the database, stopped or not, does not hold it back
	// and starts again without it.
	share("A", "B")
	if err := d.RemoveContainer(ctx, b, true); err != nil {
		t.Fatal(err)
	}
	if err := d.RemoveProjectNetworks(ctx, "B"); err != nil {
		t.Fatal(err)
	}
	on("HOME", "A")
	if err := d.StopContainer(ctx, db, 0); err != nil {
		t.Fatal(err)
	}
	if err := d.RemoveContainer(ctx, a, true); err != nil {
		t.Fatal(err)
	}
	if err := d.RemoveProjectNetworks(ctx, "A"); err != nil {
		t.Fatal(err)
	}
	if err := d.StartContainer(ctx, db); err != nil {
		t.Fatalf("start after its guest network is gone: %v", err)
	}
	on("HOME")

	// Connected while stopped, it is reachable once started, and stays so over a restart.
	if err := d.StopContainer(ctx, db, 0); err != nil {
		t.Fatal(err)
	}
	a = launch(KindApp, "a", "A")
	share("A")
	for range 2 {
		if err := d.StartContainer(ctx, db); err != nil {
			t.Fatal(err)
		}
		reach(a, dbName, true)
		if err := d.StopContainer(ctx, db, 0); err != nil {
			t.Fatal(err)
		}
	}
	share()
	on("HOME")

	// Only the database's own container, on a network of its own.
	if err := d.ShareDatabase(ctx, d.prefix+"-a", "a", []string{"HOME"}); err == nil {
		t.Fatal("shared an app")
	}
	if err := d.ShareDatabase(ctx, dbName, "other", []string{"A"}); err == nil {
		t.Fatal("shared the container of another database")
	}
	launch(KindDatabase, "legacy", "")
	if err := d.ShareDatabase(ctx, d.prefix+"-legacy", "legacy", []string{"A"}); err == nil {
		t.Fatal("shared a database from the infrastructure network")
	}
	if err := d.ShareDatabase(ctx, d.prefix+"-none", "none", []string{"A"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing container: %v", err)
	}
}
