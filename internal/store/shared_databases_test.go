package store

import (
	"errors"
	"slices"
	"testing"
)

// The networks opened to a shared database are its own team's, whatever the names are.
func TestAppNetworksStayInOrganisation(t *testing.T) {
	s := open(t)
	ctx := t.Context()
	owner, err := s.CreateUser(ctx, "o@example.com", "hash", "owner")
	if err != nil {
		t.Fatal(err)
	}
	org, err := s.CreateOrganization(ctx, "Second", "second", owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	web, isolated := "web", ""
	keys := map[string][]string{}
	for _, o := range []string{DefaultOrgID, org.ID} {
		scoped := WithOrg(ctx, o)
		private, err := s.CreateProject(scoped, "private-"+o, "")
		if err != nil {
			t.Fatal(err)
		}
		shared, err := s.CreateProjectWithNetwork(scoped, "shared-"+o, "", false)
		if err != nil {
			t.Fatal(err)
		}
		app := func(project, name string, vpc *string) App {
			t.Helper()
			a, err := s.CreateApp(scoped, project, AppInput{Name: name, SourceType: SourceImage, Image: "nginx", Port: 80, VPC: vpc})
			if err != nil {
				t.Fatal(err)
			}
			return a
		}
		named, alone, plain, legacy := app(private.ID, "named", &web), app(private.ID, "alone", &isolated), app(private.ID, "plain", nil), app(shared.ID, "legacy", nil)
		got, err := s.AppNetworks(ctx, o)
		if err != nil || len(got) != 4 {
			t.Fatalf("networks = %v, %v", got, err)
		}
		for _, a := range []App{named, alone, plain} {
			want, err := s.WorkloadNetwork(ctx, a.ProjectID, a.ID, a.VPC)
			if err != nil || want == "" || !slices.Equal(got[a.ID], []string{want}) {
				t.Fatalf("%s: %v, want %q %v", a.Name, got[a.ID], want, err)
			}
			keys[o] = append(keys[o], want)
		}
		// The shared Docker network of legacy projects holds every team's apps.
		if len(got[legacy.ID]) != 0 {
			t.Fatalf("legacy app: %v", got[legacy.ID])
		}
	}
	for _, key := range keys[org.ID] {
		if slices.Contains(keys[DefaultOrgID], key) {
			t.Fatalf("network %s is in both organisations", key)
		}
	}
	if _, err := s.AppNetworks(ctx, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no organisation: %v", err)
	}
}

func TestSharedDatabasePlacement(t *testing.T) {
	s := open(t)
	ctx := t.Context()
	p, err := s.CreateProject(ctx, "data", "")
	if err != nil {
		t.Fatal(err)
	}
	isolated := ""
	create := func(name, worker string, vpc *string) DBInstance {
		t.Helper()
		d, err := s.CreateDBInstance(ctx, DBInstance{ProjectID: p.ID, Name: name, Engine: "postgres", Version: "18", DatabaseName: "app", Username: "app", WorkerID: worker, VPC: vpc}, map[string]string{})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.SetDBInstanceState(ctx, d.ID, StateStopped, "stopped", ""); err != nil {
			t.Fatal(err)
		}
		return d
	}
	for _, d := range []DBInstance{create("worker", "w", &isolated)} {
		if err := s.SetDBInstanceShared(ctx, d.ID, true); !errors.Is(err, ErrConflict) {
			t.Fatalf("%s: %v", d.Name, err)
		}
		if err := s.SetDBInstanceShared(ctx, d.ID, false); err != nil {
			t.Fatal(err)
		}
	}
	// On the network of its project, when that is a private one. It then stays private.
	old, err := s.CreateProjectWithNetwork(ctx, "old", "", false)
	if err != nil {
		t.Fatal(err)
	}
	own := create("own", "", nil)
	if err := s.SetDBInstanceShared(ctx, own.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := s.ChangeProjectNetwork(ctx, p, false, ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("shared database put on the network of every team: %v", err)
	}
	if _, err := s.MoveDBInstance(ctx, own.ID, old.ID); !errors.Is(err, ErrSharedNetwork) {
		t.Fatalf("moved to the network of every team: %v", err)
	}
	p, err = s.GetProject(ctx, old.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetDBInstanceShared(ctx, create("legacy", "", nil).ID, true); !errors.Is(err, ErrConflict) {
		t.Fatalf("shared from the network of every team: %v", err)
	}
	d := create("main", "", &isolated)
	if err := s.SetStoppedDBPlacement(ctx, d, nil, false); !errors.Is(err, ErrConflict) {
		t.Fatalf("put on the network of every team: %v", err)
	}
	if err := s.SetDBInstanceShared(ctx, d.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetStoppedDBPlacement(ctx, d, &isolated, true); !errors.Is(err, ErrConflict) {
		t.Fatalf("shared database became a Swarm service: %v", err)
	}
	web := "web"
	if err := s.SetStoppedDBPlacement(ctx, d, &web, false); err != nil {
		t.Fatal(err)
	}
	if got, err := s.GetDBInstance(ctx, d.ID); err != nil || !got.Shared || *got.VPC != "web" {
		t.Fatalf("moved = %+v, %v", got, err)
	}
}
