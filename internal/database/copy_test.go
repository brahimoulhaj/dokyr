package database

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"panel/internal/executor"
)

// copyTestHost plays a source of PostgreSQL major with the databases and extensions given.
type copyTestHost struct {
	*testHost
	major, others, extensions string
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
		return "plpgsql\ncitext\n", nil // pg_available_extensions of the new instance
	}
	switch sql := c.Args[len(c.Args)-1]; {
	case c.Env["PGPASSWORD"] != "s3cret":
		return "", errors.New("password authentication failed")
	case strings.Contains(sql, "server_version_num"):
		return h.major + "\n", nil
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
		{name: "unknown extension", host: copyTestHost{major: "16", extensions: "plpgsql\nvector\n"}, failed: "extensions of the source: vector"},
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
			in := input(p, "", tc.version)
			d, op, notes, err := s.CopyPostgres(context.Background(), src, in)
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
		if a, b, c := SuggestInstance(tc[0], tc[1], tc[2]); a != tc[3] || b != tc[4] || c != tc[5] {
			t.Errorf("%v = %q, %q, %q", tc[:3], a, b, c)
		}
	}
}
