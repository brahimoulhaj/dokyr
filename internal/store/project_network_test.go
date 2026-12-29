package store

import (
	"path/filepath"
	"testing"
)

// Databases shared before the project network could be stay so, and the others not.
func TestSharedDatabaseUpgrade(t *testing.T) {
	ctx := t.Context()
	s, err := Open(filepath.Join(t.TempDir(), "upgrade.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err = s.migrate(ctx, 75); err != nil {
		t.Fatal(err)
	}
	_, err = s.db.ExecContext(ctx, `
 INSERT INTO projects(id,name,created_at,updated_at) VALUES ('a','shop','now','now');
 INSERT INTO db_instances(id,project_id,name,version,database_name,username,credentials,created_at,updated_at,vpc,shared) VALUES
  ('open','a','open','18','db','user','{}','now','now','',1),('own','a','own','18','db','user','{}','now','now',NULL,0),('web','a','web','18','db','user','{}','now','now','web',0);`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]bool{"open": true, "own": false, "web": false} {
		if d, err := s.GetDBInstance(ctx, id); err != nil || d.Shared != want || d.Name != id {
			t.Fatalf("%s = %+v, %v", id, d, err)
		}
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE db_instances SET worker_id='w' WHERE id='open'"); err == nil {
		t.Fatal("a shared database on a worker")
	}
}

func TestProjectNetworkUpgrade(t *testing.T) {
	ctx := t.Context()
	s, err := Open(filepath.Join(t.TempDir(), "upgrade.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err = s.migrate(ctx, 59); err != nil {
		t.Fatal(err)
	}
	_, err = s.db.ExecContext(ctx, `
 INSERT INTO projects(id,name,created_at,updated_at) VALUES ('a','shop','now','now'),('b','empty','now','now'),('c','data','now','now');
 INSERT INTO apps(id,project_id,name,image,port,created_at,updated_at) VALUES ('web','a','web','nginx',80,'now','now');
 INSERT INTO db_instances(id,project_id,name,engine,version,database_name,username,credentials,created_at,updated_at) VALUES ('db','c','db','postgres','18','db','user','{}','now','now');`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	fresh, err := s.CreateProject(ctx, "new", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.UpdateProject(ctx, fresh.ID, "renamed", ""); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"a": "", "b": "b", "c": "", fresh.ID: fresh.ID} {
		key, err := s.ProjectNetwork(ctx, id)
		if err != nil || key != want {
			t.Fatalf("network for %q: %q %v", id, key, err)
		}
		p, err := s.GetProject(ctx, id)
		if err != nil || p.PrivateNetwork != (want != "") {
			t.Fatalf("project %q: %+v %v", id, p, err)
		}
	}
	if _, err = s.ProjectNetwork(ctx, "missing"); err != ErrNotFound {
		t.Fatalf("missing project: %v", err)
	}

	source, err := s.GetProject(ctx, "c")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ChangeProjectNetwork(ctx, source, true, "switch"); err != nil {
		t.Fatal(err)
	}
	if active, err := s.NetworkMigrationActive(ctx); err != nil || !active {
		t.Fatalf("expected active migration: %v", err)
	}
	if _, err := s.MoveDBInstance(ctx, "db", "a"); err != ErrDBInstanceBusy {
		t.Fatalf("move during migration: %v", err)
	}
	if err := s.ChangeProjectNetwork(ctx, source, true, "switch"); err != ErrConflict {
		t.Fatalf("stale request: %v", err)
	}
}
