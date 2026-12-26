package database

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"panel/internal/executor"
	"panel/internal/store"
)

func TestMySQLDumpEdit(t *testing.T) {
	data := "INSERT INTO `t` VALUES (1,'" + strings.Repeat("x", 3*lineHead) + "CREATE DEFINER=`wp`@`%` ');\n"
	in := "ALTER DATABASE `wp` CHARACTER SET utf8mb4 COLLATE utf8mb4_bin ;\nALTER DATABASE `wp2` CHARACTER SET latin1 ;\nCREATE DEFINER=`wp`@`%` FUNCTION `f`() RETURNS int\n" +
		"/*!50013 DEFINER=`root`@`localhost` SQL SECURITY DEFINER */\n" +
		"/*!50003 CREATE*/ /*!50017 DEFINER=`o``dd`@`10.0.%`*/ /*!50003 TRIGGER `a` BEFORE INSERT ON `t`\n" +
		"/*!50106 CREATE*/ /*!50117 DEFINER=`wp`@`%`*/ /*!50106 EVENT `e` ON SCHEDULE EVERY 1 DAY\n" +
		"/*!50003 SET sql_mode              = 'STRICT_TRANS_TABLES,NO_AUTO_CREATE_USER,NO_ENGINE_SUBSTITUTION' */ ;\n" +
		"/*!50003 SET sql_mode              = 'NO_AUTO_CREATE_USER' */ ;\n" +
		data + "  SELECT 'DEFINER=`wp`@`%`';\nlast line, unfinished"
	want := "ALTER DATABASE `new` CHARACTER SET utf8mb4 COLLATE utf8mb4_bin ;\nALTER DATABASE `wp2` CHARACTER SET latin1 ;\nCREATE DEFINER=`app`@`%` FUNCTION `f`() RETURNS int\n" +
		"/*!50013 DEFINER=`app`@`%` SQL SECURITY DEFINER */\n" +
		"/*!50003 CREATE*/ /*!50017 DEFINER=`app`@`%`*/ /*!50003 TRIGGER `a` BEFORE INSERT ON `t`\n" +
		"/*!50106 CREATE*/ /*!50117 DEFINER=`app`@`%`*/ /*!50106 EVENT `e` ON SCHEDULE EVERY 1 DAY\n" +
		"/*!50003 SET sql_mode              = 'STRICT_TRANS_TABLES,NO_ENGINE_SUBSTITUTION' */ ;\n" +
		"/*!50003 SET sql_mode              = '' */ ;\n" +
		data + "  SELECT 'DEFINER=`wp`@`%`';\nlast line, unfinished"
	for _, size := range []int{1, 7, lineHead, 1 << 20} { // however the dump is cut into writes
		var out bytes.Buffer
		e := &lineEditor{w: &out, edit: mysqlDumpEdit(store.DBInstance{Engine: "mysql", Username: "app", DatabaseName: "new"}, "wp")}
		if _, err := io.CopyBuffer(struct{ io.Writer }{e}, struct{ io.Reader }{strings.NewReader(in)}, make([]byte, size)); err != nil {
			t.Fatal(err)
		}
		if err := e.flush(); err != nil {
			t.Fatal(err)
		}
		if out.String() != want {
			t.Errorf("in writes of %d: %.700s", size, out.String())
		}
	}
}

// mysqlCopyHost runs a MySQL or MariaDB app called blog.
type mysqlCopyHost struct {
	*testHost
	env, version, databases string
	rootWorks               bool
	dumpedAs, loaded        string
}

func (h *mysqlCopyHost) ServiceContainer(context.Context, string) (string, error) {
	return "app-blog", nil
}

func (h *mysqlCopyHost) ExecOutput(_ context.Context, _ string, c executor.Command) (string, error) {
	args := strings.Join(c.Args, " ")
	switch {
	case args == "printenv":
		return h.env, nil
	case strings.Contains(args, "--user=root") && (!h.rootWorks || c.Env["MYSQL_PWD"] != "r00t"), !strings.Contains(args, "--user=root") && c.Env["MYSQL_PWD"] != "s3=cret":
		return "", errors.New("access denied")
	case strings.Contains(args, "VERSION()"):
		return h.version + "\n", nil
	case strings.Contains(args, "schemata"):
		return h.databases, nil
	}
	return "1\n", nil
}

func (h *mysqlCopyHost) ExecStream(_ context.Context, cid string, c executor.Command, in io.Reader, out io.Writer) error {
	if cid == "app-blog" {
		h.dumpedAs = strings.Join(c.Args, " ")
		_, err := io.WriteString(out, "CREATE DEFINER=`wp`@`%` VIEW v;\n")
		return err
	}
	raw, err := io.ReadAll(in)
	h.loaded = string(raw)
	return err
}

func TestCopyMySQLApp(t *testing.T) {
	const user = "MYSQL_DATABASE=wp\nMYSQL_USER=wp\nMYSQL_PASSWORD=s3=cret\n"
	for _, tc := range []struct {
		name, engine        string
		host                mysqlCopyHost
		want, as, note      string
		unreadable, refused string // by AppSource, by Copy
	}{
		{name: "random root password", engine: "mysql", host: mysqlCopyHost{env: user + "MYSQL_RANDOM_ROOT_PASSWORD=1\n", version: "8.0.43", databases: "wp\n"}, want: "8.4", as: "wp"},
		{name: "root", engine: "mysql", host: mysqlCopyHost{env: user + "MYSQL_ROOT_PASSWORD=r00t\n", rootWorks: true, version: "8.4.2", databases: "other\nwp\n"}, want: "8.4", as: "root", note: "other"},
		{name: "root password changed since", engine: "mysql", host: mysqlCopyHost{env: user + "MYSQL_ROOT_PASSWORD=r00t\n", version: "9.1.0", databases: "wp\n"}, want: "9.7", as: "wp"},
		{name: "only database", engine: "mysql", host: mysqlCopyHost{env: "MYSQL_ROOT_PASSWORD=r00t\n", rootWorks: true, version: "8.4.2", databases: "wp\n"}, want: "8.4", as: "root"},
		{name: "no database named", engine: "mysql", host: mysqlCopyHost{env: "MYSQL_ROOT_PASSWORD=r00t\n", rootWorks: true, databases: "a\nb\n"}, unreadable: "MYSQL_DATABASE"},
		{name: "wrong password", engine: "mysql", host: mysqlCopyHost{env: "MYSQL_ROOT_PASSWORD=r00t\n"}, unreadable: "did not accept"},
		{name: "database not there", engine: "mysql", host: mysqlCopyHost{env: user, version: "8.4.2", databases: "x\n"}, refused: "no database wp"},
		{name: "too new", engine: "mysql", host: mysqlCopyHost{env: user, version: "26.10.0", databases: "wp\n"}, refused: "the source runs MySQL 26.10"},
		{name: "another server", engine: "mysql", host: mysqlCopyHost{env: user, version: "11.8.2-MariaDB-ubu2404", databases: "wp\n"}, refused: "not a MySQL server"},
		{name: "mariadb", engine: "mariadb", host: mysqlCopyHost{env: "MARIADB_DATABASE=wp\nMARIADB_USER=wp\nMARIADB_PASSWORD=s3=cret\n", version: "10.6.22-MariaDB-ubu2204", databases: "wp\n"}, want: "10.11", as: "wp"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, base, p := testService(t)
			h := tc.host
			h.testHost = base
			s.ex = &h
			s.AppContainer = func(_ context.Context, id string) (string, error) { return "app-" + id, nil }
			ctx := context.Background()
			src, err := s.AppSource(ctx, "blog", tc.engine)
			if tc.unreadable != "" {
				if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), tc.unreadable) {
					t.Fatalf("source = %v", err)
				}
				return
			}
			if err != nil || src.Database != "wp" {
				t.Fatalf("source = %+v, %v", src, err)
			}
			d, op, notes, err := s.Copy(ctx, src, input(p, tc.engine, ""))
			s.Wait()
			if tc.refused != "" {
				if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), tc.refused) {
					t.Fatalf("copy = %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			op, _ = s.st.GetDBOperation(ctx, op.ID)
			if op.Status != "succeeded" || d.Version != tc.want || !strings.Contains(h.dumpedAs, "--user="+tc.as+" ") || h.loaded != "CREATE DEFINER=`app`@`%` VIEW v;\n" {
				t.Fatalf("operation = %+v, version %s, dumped as %s, loaded %q", op, d.Version, h.dumpedAs, h.loaded)
			}
			if tc.note == "" && len(notes) != 0 || tc.note != "" && (len(notes) != 1 || !strings.Contains(notes[0], tc.note)) {
				t.Errorf("notes = %v", notes)
			}
		})
	}
}

// The root password Dokploy remembers may have been changed on the server since.
func TestCopyMySQLServiceRootPassword(t *testing.T) {
	for works, as := range map[bool]string{true: "root", false: "wp"} {
		s, base, p := testService(t)
		h := &mysqlCopyHost{testHost: base, rootWorks: works, version: "8.4.2", databases: "wp\n"}
		s.ex = h
		src := CopySource{Service: "blog-db", Database: "wp", Username: "wp", Password: "s3=cret", RootPassword: "r00t"}
		_, op, _, err := s.Copy(context.Background(), src, input(p, "mysql", ""))
		if err != nil {
			t.Fatal(err)
		}
		s.Wait()
		if op, _ = s.st.GetDBOperation(context.Background(), op.ID); op.Status != "succeeded" || !strings.Contains(h.dumpedAs, "--user="+as+" ") {
			t.Errorf("root password works %v: %+v, dumped as %s", works, op, h.dumpedAs)
		}
	}
}
