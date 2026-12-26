package database

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"panel/internal/executor"
	"panel/internal/store"
)

// copyTestHost plays a source of PostgreSQL major with the databases and extensions given.
type copyTestHost struct {
	*testHost
	major, others, extensions string
	vector                    bool // the source uses pgvector, which the new instance has
	dumpError                 bool
	loaded                    string
	load                      []string
}

func (h *copyTestHost) ServiceContainer(_ context.Context, service string) (string, error) {
	if service != "shop-db-srv" {
		return "", executor.ErrNotFound
	}
	return "source", nil
}

func (h *copyTestHost) ExecOutput(_ context.Context, cid string, c executor.Command) (string, error) {
	if cid != "source" {
		if h.vector {
			return "plpgsql\nvector\n", nil
		}
		return "plpgsql\ncitext\n", nil // pg_available_extensions of the new instance
	}
	switch sql := c.Args[len(c.Args)-1]; {
	case c.Env["PGPASSWORD"] != "s3cret":
		return "", errors.New("password authentication failed")
	case strings.Contains(sql, "server_version_num"):
		return h.major + "\n", nil
	case strings.Contains(sql, "extname = 'vector'"):
		if h.vector {
			return "vector\n", nil
		}
		return "", nil
	case strings.Contains(sql, "pg_database"):
		return h.others, nil
	}
	return h.extensions, nil
}

func (h *copyTestHost) ExecStream(_ context.Context, cid string, c executor.Command, in io.Reader, out io.Writer) error {
	if cid == "source" {
		if _, err := io.WriteString(out, "CREATE TABLE t();\n"); err != nil {
			return err
		}
		if h.dumpError {
			return errors.New("connection lost")
		}
		return nil
	}
	raw, err := io.ReadAll(in)
	h.loaded, h.load = string(raw), c.Args
	return err
}

func TestCopyPostgres(t *testing.T) {
	source := CopySource{Service: "shop-db-srv", Database: "Shop", Username: "shop", Password: "s3cret"}
	for _, tc := range []struct {
		name    string
		host    copyTestHost
		version string
		source  func(*CopySource)
		refused string // before anything is created
		failed  string // by the operation
		want    string // version of the new instance
	}{
		{name: "older source", host: copyTestHost{major: "15", extensions: "plpgsql\ncitext\n"}, want: "16"},
		{name: "chosen version", host: copyTestHost{major: "16"}, version: "18", want: "18"},
		{name: "older target", host: copyTestHost{major: "17"}, version: "16", refused: "the source runs PostgreSQL 17"},
		{name: "newer than supported", host: copyTestHost{major: "99"}, refused: "the source runs PostgreSQL 99"},
		{name: "wrong password", host: copyTestHost{major: "16"}, source: func(c *CopySource) { c.Password = "x" }, refused: "did not accept"},
		{name: "not running here", host: copyTestHost{major: "16"}, source: func(c *CopySource) { c.Service = "other" }, refused: "not running on this server"},
		{name: "connection string as a name", host: copyTestHost{major: "16"}, source: func(c *CopySource) { c.Database = "host=evil.test" }, refused: "cannot be used"},
		{name: "unknown extension", host: copyTestHost{major: "16", extensions: "plpgsql\npostgis\n"}, failed: "extensions of the source: postgis"},
		{name: "pgvector source", host: copyTestHost{major: "17", vector: true, extensions: "plpgsql\nvector\n"}, want: "17-pgvector"},
		{name: "pgvector source without it", host: copyTestHost{major: "17", vector: true}, version: "18", refused: "choose a version with pgvector"},
		{name: "broken dump", host: copyTestHost{major: "16", dumpError: true}, failed: "could not be dumped"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, base, p := testService(t)
			h := tc.host
			h.testHost, h.others = base, "analytics\n"
			s.ex = &h
			src := source
			if tc.source != nil {
				tc.source(&src)
			}
			in := input(p, "postgres", tc.version)
			d, op, notes, err := s.Copy(context.Background(), src, in)
			s.Wait()
			if tc.refused != "" {
				list, _ := s.st.ListDBInstances(context.Background())
				if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), tc.refused) || len(list) != 0 {
					t.Fatalf("err = %v, instances %v", err, list)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(notes) != 1 || !strings.Contains(notes[0], "analytics") {
				t.Errorf("notes = %v", notes)
			}
			payload, _ := s.st.DBOperationPayload(context.Background(), op.ID)
			if payload["copy_password"] != "" {
				t.Error("the source's password is kept after the copy")
			}
			op, _ = s.st.GetDBOperation(context.Background(), op.ID)
			if tc.failed != "" {
				if op.Status != "failed" || !strings.Contains(op.Error, tc.failed) || h.loaded != "" {
					t.Fatalf("operation = %+v, loaded %q", op, h.loaded)
				}
				return
			}
			if op.Status != "succeeded" || d.Version != tc.want || h.loaded != "CREATE TABLE t();\n" {
				t.Fatalf("operation = %+v, version %s, loaded %q", op, d.Version, h.loaded)
			}
			if args := strings.Join(h.load, " "); !strings.Contains(args, "--single-transaction") || !strings.Contains(args, `TO "app"`) {
				t.Errorf("load = %s", args)
			} else if h.vector != (strings.Contains(args, dropVector) && strings.Contains(args, createVector)) {
				t.Errorf("pgvector %v, load = %s", h.vector, args)
			}
		})
	}
}

func TestInterruptedCopyIsNotReplayed(t *testing.T) {
	s, _, p := testService(t)
	ctx := context.Background()
	d, err := s.st.CreateDBInstance(ctx, input(p, "postgres", "18"), map[string]string{"root_password": "r", "password": "a"})
	if err != nil {
		t.Fatal(err)
	}
	op, err := s.st.CreateDBOperationPayload(ctx, d, "create", "copy", map[string]string{"copy_service": "x", "phase": "copying"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.StartDBOperation(ctx, op.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	s.Wait()
	if op, _ = s.st.GetDBOperation(ctx, op.ID); op.Status != "failed" || !strings.Contains(op.Error, "copy was interrupted") {
		t.Fatalf("operation = %+v", op)
	}
}

func TestSuggestInstance(t *testing.T) {
	for _, tc := range [][6]string{
		{"shop-db", "shop", "shop", "shop-db", "shop", "shop"},
		{"1-Shop DB", "My-App", "postgres", "shop-db", "my_app", "app"},
		{"", "postgres", "42", "main", "app", "app"},
	} {
		if a, b, c := SuggestInstance("postgres", tc[0], tc[1], tc[2]); a != tc[3] || b != tc[4] || c != tc[5] {
			t.Errorf("%v = %q, %q, %q", tc[:3], a, b, c)
		}
	}
}

func TestReadImage(t *testing.T) {
	for ref, want := range map[string]Image{
		"postgres:16-alpine":                      {"postgres", 16, false},
		"docker.io/library/postgres:17.2":         {"postgres", 17, false},
		"postgres@sha256:abc":                     {"postgres", 0, false},
		"pgvector/pgvector:pg18-trixie":           {"postgres", 18, true},
		"docker.io/pgvector/pgvector:0.8.1-pg17":  {"postgres", 17, true},
		"pgvector/pgvector:latest":                {"postgres", 0, true},
		"redis:7.4-alpine":                        {"redis", 7, false},
		"mysql:8.0.43-debian":                     {"mysql", 800, false},
		"mysql:8":                                 {"mysql", 804, false}, // the last 8
		"mysql:lts":                               {"mysql", 0, false},
		"docker.io/library/mariadb:10.6.22-jammy": {"mariadb", 1006, false},
		"mariadb:11":                              {"mariadb", 1108, false},
		"mariadb:latest":                          {"mariadb", 0, false},
	} {
		if got, ok := ReadImage(ref); !ok || got != want {
			t.Errorf("%s = %+v, %v", ref, got, ok)
		}
	}
	for _, ref := range []string{"", "nginx:1", "postgis/postgis:16-3.4", "ghcr.io/me/postgres:16", "redis/redis-stack-server:7.2.0"} {
		if got, ok := ReadImage(ref); ok {
			t.Errorf("%s = %+v", ref, got)
		}
	}
}

func TestOffer(t *testing.T) {
	taken := func(n string) bool { return n == "shop-db" }
	for _, tc := range []struct{ image, suggested, versions, name string }{
		{"postgres:15", "16", "18 17 16 18-pgvector 17-pgvector 16-pgvector", "shop-db-2"},
		{"postgres:latest", "", "18 17 16 18-pgvector 17-pgvector 16-pgvector", "shop-db-2"},
		{"pgvector/pgvector:pg18-trixie", "18-pgvector", "18-pgvector", "shop-db-2"},
		{"redis:7", "7", "8 7", "shop-db-2"},
		{"mysql:5.7", "8.4", "9.7 8.4", "shop-db-2"},
		{"mysql:8.4", "8.4", "9.7 8.4", "shop-db-2"},
		{"mysql:9", "9.7", "9.7", "shop-db-2"},
		{"mysql:latest", "", "9.7 8.4", "shop-db-2"},
		{"mariadb:10.6", "10.11", "11.8 11.4 10.11", "shop-db-2"},
		{"mariadb:11.5", "11.8", "11.8", "shop-db-2"},
	} {
		o := Offer(tc.image, "Shop DB", "shop", "shop", taken)
		if o == nil || o.Suggested != tc.suggested || strings.Join(o.Versions, " ") != tc.versions || o.Name != tc.name {
			t.Errorf("%s = %+v", tc.image, o)
		}
	}
	if o := Offer("postgres:99", "x", "", "", taken); o != nil {
		t.Errorf("a version newer than any supported = %+v", o)
	}
	if o := Offer("mysql:26.10", "x", "", "", taken); o != nil {
		t.Errorf("a MySQL newer than any supported = %+v", o)
	}
	if o := Offer("mysql:8.4", "blog", "wp", strings.Repeat("u", 40), taken); o.Version != "8.4" || len(o.Username) != mysqlUserMax {
		t.Errorf("mysql = %+v", o)
	}
	if o := Offer("redis:8", "cache", "", "", taken); o.DatabaseName != "0" || o.Username != "default" {
		t.Errorf("redis = %+v", o)
	}
}

// redisCopyHost runs a Redis app called cache and records what the new instance is told.
type redisCopyHost struct {
	*testHost
	version, rewrite string
	loaded           string
}

func (h *redisCopyHost) ServiceContainer(context.Context, string) (string, error) {
	return "", executor.ErrNotFound
}

func (h *redisCopyHost) ExecOutput(_ context.Context, cid string, c executor.Command) (string, error) {
	switch args := strings.Join(c.Args, " "); {
	case args == "printenv":
		return "PATH=/bin\nREDIS_PASSWORD=s3=cret\n", nil
	case cid != "app-cache":
		return "# Persistence\r\naof_enabled:1\r\naof_rewrite_in_progress:0\r\naof_rewrite_scheduled:0\r\naof_last_bgrewrite_status:" + h.rewrite + "\r\n", nil
	case c.Env["REDISCLI_AUTH"] != "s3=cret":
		return "NOAUTH Authentication required.\n", nil
	}
	return "# Server\r\nredis_version:" + h.version + "\r\n", nil
}

func (h *redisCopyHost) ExecStream(_ context.Context, cid string, _ executor.Command, in io.Reader, out io.Writer) error {
	if cid == "app-cache" {
		_, err := io.WriteString(out, "REDIS0011")
		return err
	}
	raw, err := io.ReadAll(in)
	h.loaded = string(raw)
	return err
}

func TestCopyRedisApp(t *testing.T) {
	for _, tc := range []struct{ name, version, rewrite, want, refused, failed string }{
		{name: "same major", version: "7.4.1", rewrite: "ok", want: "7"},
		{name: "older source", version: "6.2.0", rewrite: "ok", want: "7"},
		{name: "newer than supported", version: "99.0.0", refused: "the source runs Redis 99"},
		{name: "disk full", version: "8.0.0", rewrite: "err", want: "8", failed: "could not be written to disk"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, base, p := testService(t)
			h := &redisCopyHost{testHost: base, version: tc.version, rewrite: tc.rewrite}
			s.ex = h
			ctx := context.Background()
			if _, err := s.AppSource(ctx, "cache", "redis"); !errors.Is(err, ErrInvalid) {
				t.Fatalf("an app that is not running = %v", err)
			}
			s.AppContainer = func(_ context.Context, id string) (string, error) { return "app-" + id, nil }
			src, err := s.AppSource(ctx, "cache", "redis")
			if err != nil || src.Password != "s3=cret" {
				t.Fatalf("source = %+v, %v", src, err)
			}
			d, op, _, err := s.Copy(ctx, src, store.DBInstance{ProjectID: p.ID, Name: "cache", Engine: "redis"})
			s.Wait()
			if tc.refused != "" {
				if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), tc.refused) {
					t.Fatalf("err = %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			op, _ = s.st.GetDBOperation(ctx, op.ID)
			if tc.failed != "" {
				if op.Status != "failed" || !strings.Contains(op.Error, tc.failed) {
					t.Fatalf("operation = %+v", op)
				}
				return
			}
			var told []string
			for _, c := range h.commands[1:] { // after the readiness check
				told = append(told, strings.Join(c.Args[2:], " "))
			}
			if op.Status != "succeeded" || d.Version != tc.want || h.loaded != "REDIS0011" || strings.Join(told, ", ") != "CONFIG SET appendonly no, DEBUG RELOAD NOSAVE, CONFIG SET appendonly yes" {
				t.Fatalf("operation = %+v, version %s, loaded %q, told %q", op, d.Version, h.loaded, told)
			}
		})
	}
}

// What only an SQL server has is refused, not run against Redis.
func TestRedisHasNoSQLFeatures(t *testing.T) {
	s, _, p := testService(t)
	ctx := context.Background()
	d, err := s.Create(ctx, store.DBInstance{ProjectID: p.ID, Name: "cache", Engine: "redis", Version: "8", DatabaseName: "ignored", Username: "ignored"})
	if err != nil {
		t.Fatal(err)
	}
	s.Wait()
	creds, _ := s.st.DBInstanceCredentials(ctx, d.ID)
	if c := Connection(d, creds); c["URL"] != "redis://default:"+creds["password"]+"@"+ContainerName(d.ID)+":6379/0" {
		t.Errorf("connection = %v", c)
	}
	s.GateImage = func(context.Context) (string, error) { return "panel", nil }
	_, catalog := s.Catalog(ctx, d.ID)
	_, manage := s.Manage(ctx, d.ID, "user_create", map[string]string{"name": "bob"})
	_, public := s.SetPublicAccess(ctx, d.ID, 16379, "")
	_, _, adminer := s.Adminer(ctx, d)
	_, policy := s.SaveBackupPolicy(ctx, store.BackupPolicy{InstanceID: d.ID, Frequency: "daily", KeepCount: 1, Scope: "instance"})
	for name, err := range map[string]error{"catalog": catalog, "manage": manage, "public": public, "adminer": adminer, "policy": policy} {
		if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "not available for Redis") {
			t.Errorf("%s = %v", name, err)
		}
	}
	if err := s.Action(ctx, d.ID, "stop"); err != nil { // no lock is left behind
		t.Error(err)
	}
}
