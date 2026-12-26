package database

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"panel/internal/executor"
	"panel/internal/store"
)

// Run on a Docker-enabled machine:
//
//	go test ./internal/database -run TestRealCopyMySQL -v
//
// Copies a MySQL and a MariaDB that run as apps, set up as WordPress stacks do (the root
// password is random), into newer managed instances. What they hold besides tables must run
// as the new application user, and the source must be as it was.
func TestRealCopyMySQL(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Docker")
	}
	for _, source := range []struct{ engine, image, want string }{{"mysql", "mysql:8.0", "8.4"}, {"mariadb", "mariadb:10.6", "10.11"}} {
		t.Run(source.engine, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			network := fmt.Sprintf("dbmy-%d", time.Now().UnixNano())
			ex, err := executor.NewDocker(executor.Options{Network: network, LabelPrefix: network})
			if err != nil {
				t.Fatal(err)
			}
			ping, stop := context.WithTimeout(ctx, 3*time.Second)
			err = ex.Ping(ping)
			stop()
			if err != nil {
				ex.Close()
				t.Skipf("Docker unavailable: %v", err)
			}
			st, err := store.Open(filepath.Join(t.TempDir(), "test.db"), "")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := st.Migrate(ctx); err != nil {
				t.Fatal(err)
			}
			p, err := st.CreateProject(ctx, "blog", "")
			if err != nil {
				t.Fatal(err)
			}
			app := network + "-app"
			svc := New(ctx, st, ex)
			svc.AppContainer = func(context.Context, string) (string, error) { return app, nil }
			var instance string
			t.Cleanup(func() {
				cancel()
				svc.Wait()
				c, stop := context.WithTimeout(context.Background(), time.Minute)
				defer stop()
				if instance != "" {
					_ = ex.RemoveContainer(c, ContainerName(instance), true)
					_ = exec.CommandContext(c, "docker", "volume", "rm", VolumeName(instance)).Run()
				}
				_ = exec.CommandContext(c, "docker", "rm", "-f", "-v", app).Run()
				_ = ex.RemoveProjectNetworks(c, p.ID)
				_ = exec.CommandContext(c, "docker", "network", "rm", network).Run()
				ex.Close()
				st.Close()
			})
			if out, err := exec.CommandContext(ctx, "docker", "run", "-d", "--name", app, "-e", "MYSQL_DATABASE=wordpress", "-e", "MYSQL_USER=wordpress", "-e", "MYSQL_PASSWORD=s3cret",
				"-e", "MYSQL_RANDOM_ROOT_PASSWORD=1", source.image, "--log-bin-trust-function-creators=1", "--sql-mode=NO_ENGINE_SUBSTITUTION").CombinedOutput(); err != nil {
				t.Fatalf("start the source: %v %s", err, out)
			}
			query := func(container, user, password, db, sql string) (string, error) {
				out, err := exec.CommandContext(ctx, "docker", "exec", "-e", "MYSQL_PWD="+password, container, source.engine, "--protocol=tcp", "--host=127.0.0.1", "--default-character-set=utf8mb4",
					"--user="+user, "--batch", "--skip-column-names", db, "-e", sql).CombinedOutput()
				return strings.TrimSpace(string(out)), err
			}
			for {
				if _, err := query(app, "wordpress", "s3cret", "wordpress", "SELECT 1"); err == nil {
					break
				}
				select {
				case <-ctx.Done():
					t.Fatal("the source never came up")
				case <-time.After(300 * time.Millisecond):
				}
			}
			if out, err := query(app, "wordpress", "s3cret", "wordpress", `
				CREATE TABLE wp_posts (id INT AUTO_INCREMENT PRIMARY KEY, title VARCHAR(100), body LONGTEXT, raw LONGBLOB, posted DATETIME NOT NULL DEFAULT '0000-00-00 00:00:00') DEFAULT CHARSET=utf8mb4;
				INSERT INTO wp_posts (title, body) VALUES ('مرحبا 🎉', 'a\nCREATE DEFINER=`+"`wordpress`@`%`"+` line; \\! touch /tmp/ran\nend');
				INSERT INTO wp_posts (title, body, raw) VALUES ('long', REPEAT('x', 3000000), UNHEX('00FF0A1A5C27'));
				CREATE TABLE wp_log (n INT);
				CREATE VIEW wp_recent AS SELECT id, title FROM wp_posts;
				CREATE TRIGGER logged AFTER INSERT ON wp_posts FOR EACH ROW INSERT INTO wp_log VALUES (NEW.id);
				CREATE FUNCTION posts() RETURNS INT READS SQL DATA RETURN (SELECT COUNT(*) FROM wp_posts);
				CREATE PROCEDURE clean() DELETE FROM wp_log;
				CREATE EVENT tidy ON SCHEDULE EVERY 1 DAY DO CALL clean();
				ALTER DATABASE wordpress COLLATE utf8mb4_bin; -- the dump then names the database`); err != nil {
				t.Fatalf("fill the source: %v %s", err, out)
			}

			const first = "SELECT title, MD5(body), posted FROM wp_posts WHERE id = 1"
			original, err := query(app, "wordpress", "s3cret", "wordpress", first)
			if err != nil || !strings.HasPrefix(original, "مرحبا 🎉\t") || !strings.HasSuffix(original, "\t0000-00-00 00:00:00") {
				t.Fatalf("source = %q %v", original, err)
			}

			src, err := svc.AppSource(ctx, "blog", source.engine)
			if err != nil {
				t.Fatal(err)
			}
			d, op, _, err := svc.Copy(ctx, src, input(p, source.engine, ""))
			if err != nil {
				t.Fatal(err)
			}
			instance = d.ID
			svc.Wait()
			if op, err = st.GetDBOperation(ctx, op.ID); err != nil || op.Status != "succeeded" || d.Version != source.want {
				t.Fatalf("copy = %+v, version %s, %v", op, d.Version, err)
			}
			creds, err := st.DBInstanceCredentials(ctx, d.ID)
			if err != nil {
				t.Fatal(err)
			}
			for _, tc := range []struct{ sql, want string }{
				{first, original},
				{"SELECT LENGTH(body), HEX(raw) FROM wp_posts WHERE id = 2", "3000000\t00FF0A1A5C27"},
				{"SELECT COUNT(*) FROM wp_recent", "2"},
				{"INSERT INTO wp_posts (title, body, posted) VALUES ('new', '', NOW()); SELECT n FROM wp_log", "3"},
				{"SELECT posts()", "3"},
				{"CALL clean(); SELECT COUNT(*) FROM wp_log", "0"},
				{"SELECT DEFINER FROM information_schema.views WHERE table_schema = 'app' UNION SELECT DEFINER FROM information_schema.triggers WHERE trigger_schema = 'app' UNION SELECT DEFINER FROM information_schema.routines WHERE routine_schema = 'app' UNION SELECT DEFINER FROM information_schema.events WHERE event_schema = 'app'", "app@%"},
				{"ALTER TABLE wp_log ADD COLUMN note TEXT; CREATE TRIGGER more BEFORE INSERT ON wp_log FOR EACH ROW SET NEW.note = 'x'; INSERT INTO wp_log (n) VALUES (9); SELECT note FROM wp_log", "x"}, // what an update of the app does
			} {
				if out, err := query(ContainerName(d.ID), "app", creds["password"], "app", tc.sql); err != nil || out != tc.want {
					t.Errorf("%s: %.200q, want %q (%v)", tc.sql, out, tc.want, err)
				}
			}
			if err := exec.CommandContext(ctx, "docker", "exec", ContainerName(d.ID), "test", "!", "-e", "/tmp/ran").Run(); err != nil {
				t.Error("the data of a dump ran as a command")
			}
			if out, err := query(app, "wordpress", "s3cret", "wordpress", "SELECT posts()"); err != nil || out != "2" {
				t.Errorf("source after the copy: %q %v", out, err)
			}
		})
	}
}
