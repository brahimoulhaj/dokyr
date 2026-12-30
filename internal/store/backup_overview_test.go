package store

import (
	"context"
	"testing"
	"time"
)

func volumeSources(a App) []string {
	out := []string{}
	for _, m := range a.Mounts {
		if m.Type == "volume" {
			out = append(out, m.Source)
		}
	}
	return out
}

// TestBackupStates: the newest result of each database server and volume, its newest good
// one next to it, and nothing of another organisation.
func TestBackupStates(t *testing.T) {
	s, ctx := open(t), context.Background()
	p, err := s.CreateProject(ctx, "Shop", "")
	if err != nil {
		t.Fatal(err)
	}
	conn, err := s.CreateS3Connection(ctx, S3Input{S3Connection: S3Connection{Name: "s3", Endpoint: "s3.example.com", Bucket: "b"}, SecretKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	database := func(name, engine string) DBInstance {
		d, err := s.CreateDBInstance(ctx, DBInstance{ProjectID: p.ID, Name: name, Engine: engine, Version: "18", DatabaseName: "app", Username: "app"}, map[string]string{})
		if err != nil {
			t.Fatal(err)
		}
		if ops, err := s.db.ExecContext(ctx, `UPDATE db_operations SET status = 'succeeded' WHERE instance_id = ?`, d.ID); err != nil {
			t.Fatal(ops, err)
		}
		return d
	}
	backup := func(d DBInstance, reason string) {
		op, err := s.CreateDBOperation(ctx, d, "backup")
		if err != nil {
			t.Fatal(err)
		}
		if err := s.StartDBOperation(ctx, op.ID); err != nil {
			t.Fatal(err)
		}
		if err := s.AddDBBackup(ctx, DBBackup{ID: op.ID, InstanceID: d.ID, S3ConnectionID: conn.ID, ObjectKey: "k", Scope: "instance"}); err != nil {
			t.Fatal(err)
		}
		if reason == "" {
			if err := s.CompleteDBBackup(ctx, op.ID, 42); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.FinishDBOperation(ctx, op.ID, reason); err != nil {
			t.Fatal(err)
		}
	}
	main, never := database("main", "postgres"), database("never", "mariadb")
	database("cache", "redis")
	backup(main, "")
	backup(main, "disk full")
	if _, err := s.SaveBackupPolicy(ctx, BackupPolicy{InstanceID: main.ID, S3ConnectionID: conn.ID, Enabled: true, Frequency: "daily", Hour: 2, KeepCount: 7, Scope: "instance", NextRunAt: time.Now()}); err != nil {
		t.Fatal(err)
	}

	databases, err := s.DatabaseBackupStates(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(databases) != 2 || databases[0].ID != main.ID || databases[1].ID != never.ID {
		t.Fatalf("databases = %+v", databases)
	}
	if d := databases[0]; d.ProjectName != "Shop" || len(d.Policies) != 1 || d.Last == nil || d.Last.Status != "failed" || d.Last.Error != "disk full" ||
		d.LastSuccess == nil || d.LastSuccess.Status != "succeeded" || d.LastSuccess.Size != 42 {
		t.Fatalf("main = %+v, last %+v, good %+v", d, d.Last, d.LastSuccess)
	}
	if d := databases[1]; d.Last != nil || d.LastSuccess != nil || d.Policies == nil {
		t.Fatalf("never = %+v", d)
	}

	app := func(name string, volumes ...string) App {
		in := AppInput{Name: name, SourceType: "image", Image: "nginx:1", Port: 80}
		for _, v := range volumes {
			in.Mounts = append(in.Mounts, AppMount{Type: "volume", Source: v, Target: "/" + v})
		}
		a, err := s.CreateApp(ctx, p.ID, in)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	web, worker := app("web", "uploads", "cache"), app("worker", "uploads")
	app("plain")
	good, err := s.CreateVolumeBackup(ctx, worker.ID, "worker", "uploads", conn.ID, "k")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishVolumeBackup(ctx, good.ID, 7, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateVolumeBackup(ctx, web.ID, "web", "uploads", conn.ID, "k2"); err != nil {
		t.Fatal(err)
	}
	volumes, err := s.VolumeBackupStates(ctx, volumeSources)
	if err != nil {
		t.Fatal(err)
	}
	if len(volumes) != 2 || volumes[0].Volume != "uploads" || volumes[1].Volume != "cache" {
		t.Fatalf("volumes = %+v", volumes)
	}
	if v := volumes[0]; len(v.Apps) != 2 || v.Apps[0].ID != web.ID || v.Last.Status != "running" || v.LastSuccess == nil || v.LastSuccess.Size != 7 || v.S3ConnectionID != conn.ID {
		t.Fatalf("uploads = %+v, last %+v, good %+v", v, v.Last, v.LastSuccess)
	}
	if v := volumes[1]; v.Last != nil || v.LastSuccess != nil {
		t.Fatalf("cache = %+v", v)
	}

	if _, err := s.db.ExecContext(ctx, `INSERT INTO organizations (id, name, slug, created_at, updated_at) VALUES ('beta', 'Beta', 'beta', 'now', 'now')`); err != nil {
		t.Fatal(err)
	}
	beta := WithOrg(ctx, "beta")
	databases, err = s.DatabaseBackupStates(beta)
	if err != nil || len(databases) != 0 {
		t.Fatalf("another organisation sees databases %+v, %v", databases, err)
	}
	volumes, err = s.VolumeBackupStates(beta, volumeSources)
	if err != nil || len(volumes) != 0 {
		t.Fatalf("another organisation sees volumes %+v, %v", volumes, err)
	}
	// A volume of the same name in the other organisation does not show this one's backups.
	bp, err := s.CreateProject(beta, "Beta", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateApp(beta, bp.ID, AppInput{Name: "web", SourceType: "image", Image: "nginx:1", Port: 80, Mounts: []AppMount{{Type: "volume", Source: "uploads", Target: "/data"}}}); err != nil {
		t.Fatal(err)
	}
	volumes, err = s.VolumeBackupStates(beta, volumeSources)
	if err != nil || len(volumes) != 1 || volumes[0].Last != nil || len(volumes[0].Apps) != 1 {
		t.Fatalf("another organisation's volume = %+v, %v", volumes, err)
	}
}
