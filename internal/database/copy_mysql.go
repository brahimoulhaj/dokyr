package database

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"panel/internal/executor"
	"panel/internal/store"
)

// mysqlClient runs one of the source's own programs over its socket, where the
// administrator may always sign in. MariaDB's have MySQL's names before 10.5, and only
// their own since 11.
func (c CopySource) mysqlClient(engine, program string, args ...string) executor.Command {
	command := []string{program}
	if engine == "mariadb" {
		own := map[string]string{"mysql": "mariadb", "mysqldump": "mariadb-dump"}[program]
		command = []string{"sh", "-c", `p=$1 q=$2; shift 2; command -v "$p" >/dev/null || p=$q; exec "$p" "$@"`, "sh", own, program}
	}
	command = append(command, "--protocol=socket", "--user="+c.Username, "--default-character-set=utf8mb4")
	return executor.Command{Args: append(command, args...), Env: map[string]string{"MYSQL_PWD": c.Password}}
}

func (c CopySource) mysqlQuery(engine, sql string) executor.Command {
	return c.mysqlClient(engine, "mysql", "--connect-timeout=5", "--batch", "--skip-column-names", "-e", sql)
}

// mysqlDump needs no more than what an application user has on its own database.
func (c CopySource) mysqlDump(engine string) executor.Command {
	args := []string{"--single-transaction", "--quick", "--routines", "--events", "--triggers", "--skip-add-locks", "--hex-blob", "--no-tablespaces"}
	if engine == "mysql" {
		args = append(args, "--set-gtid-purged=OFF")
	}
	return c.mysqlClient(engine, "mysqldump", append(args, c.Database)...)
}

// mysqlAppSource completes the source from the variables of the official images. It signs
// in as the administrator, who sees every routine, or else as the application user: many
// stacks leave the administrator a random password.
func mysqlAppSource(ctx context.Context, host foreignHost, cid, engine string, env map[string]string, src CopySource) (CopySource, error) {
	get := func(name string) string {
		if engine == "mariadb" {
			return cmp.Or(env["MARIADB_"+name], env["MYSQL_"+name])
		}
		return env["MYSQL_"+name]
	}
	src.Database, src.AppUser = get("DATABASE"), get("USER")
	src.Username, src.Password = src.AppUser, get("PASSWORD")
	src.RootPassword = get("ROOT_PASSWORD")
	if src.Username == "" {
		src.Username, src.Password = "root", src.RootPassword
	}
	src = src.asRoot(ctx, host, cid, engine)
	if src.Database != "" {
		return src, nil
	}
	list, err := mysqlDatabases(ctx, host, cid, engine, src)
	if err != nil {
		return src, fmt.Errorf("%w: the database did not accept the user and password in the app's variables", ErrInvalid)
	}
	if len(list) != 1 {
		return src, fmt.Errorf("%w: name the database to copy in the app's MYSQL_DATABASE variable, deploy it and try again", ErrInvalid)
	}
	src.Database = list[0]
	return src, nil
}

// asRoot is the source signed in to as the administrator, or as it was when RootPassword is
// not, or no longer, the administrator's.
func (c CopySource) asRoot(ctx context.Context, host foreignHost, cid, engine string) CopySource {
	root := c
	root.Username, root.Password, root.RootPassword = "root", c.RootPassword, ""
	c.RootPassword = ""
	if root.Password == "" {
		return c
	}
	if _, err := host.ExecOutput(ctx, cid, root.mysqlQuery(engine, "SELECT 1")); err != nil {
		return c
	}
	return root
}

func mysqlDatabases(ctx context.Context, host foreignHost, cid, engine string, src CopySource) ([]string, error) {
	out, err := host.ExecOutput(ctx, cid, src.mysqlQuery(engine, "SELECT schema_name FROM information_schema.schemata WHERE schema_name NOT IN ('mysql','sys','information_schema','performance_schema') ORDER BY 1"))
	return lines(out), err
}

var mysqlVersion = regexp.MustCompile(`^(\d+)\.(\d+)\.`)

// checkMySQLSource completes and validates the instance to create for a source.
func checkMySQLSource(ctx context.Context, host foreignHost, cid string, src CopySource, in store.DBInstance) (_ store.DBInstance, notes []string, err error) {
	out, err := host.ExecOutput(ctx, cid, src.mysqlQuery(in.Engine, "SELECT VERSION()"))
	if err != nil {
		return in, nil, fmt.Errorf("%w: the source database did not accept its user and password", ErrInvalid)
	}
	m := mysqlVersion.FindStringSubmatch(strings.TrimSpace(out))
	if m == nil || strings.Contains(out, "MariaDB") != (in.Engine == "mariadb") {
		return in, nil, fmt.Errorf("%w: the source is not a %s server", ErrInvalid, engineName(in.Engine))
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	from := release(major, minor)
	if in.Version == "" {
		in.Version = closest(in.Engine, from, false)
	}
	if target, _ := engineRelease(in.Engine, in.Version); target < from {
		return in, nil, fmt.Errorf("%w: the source runs %s %d.%d; choose the same version or a newer one", ErrInvalid, engineName(in.Engine), major, minor)
	}
	if err = Validate(in); err != nil {
		return in, nil, err
	}
	all, err := mysqlDatabases(ctx, host, cid, in.Engine, src)
	if err != nil {
		return in, nil, fmt.Errorf("%w: the source's databases could not be listed", ErrInvalid)
	}
	if !slices.Contains(all, src.Database) {
		return in, nil, fmt.Errorf("%w: the source has no database %s, or its user cannot read it", ErrInvalid, src.Database)
	}
	if others := slices.DeleteFunc(all, func(n string) bool { return n == src.Database }); len(others) > 0 {
		notes = append(notes, fmt.Sprintf("Only the database %s is copied. The source also has: %s.", src.Database, strings.Join(others, ", ")))
	}
	return in, notes, nil
}

func (s *Service) copyMySQL(ctx context.Context, host foreignHost, cid string, d store.DBInstance, credentials map[string]string, src CopySource) error {
	// The whole dump first: MySQL cannot take back half of one that broke off.
	spool, err := spoolDump(ctx, host, cid, src.mysqlDump(d.Engine))
	if err != nil {
		return err
	}
	defer spool.Close()
	z, err := gzip.NewReader(spool)
	if err != nil {
		return errors.New("Copy failed: the dump could not be read back")
	}
	load := adminCommand(d, credentials, d.DatabaseName, "")
	// The client then runs nothing but SQL: a dump may not contain commands of its own.
	load.Args = append(load.Args, "--binary-mode")
	r, w := io.Pipe()
	go func() {
		e := &lineEditor{w: w, edit: mysqlDumpEdit(d, src.Database)}
		_, err := io.Copy(e, z)
		if err == nil {
			err = e.flush()
		}
		w.CloseWithError(err)
	}()
	defer r.Close() // ends the goroutine when the load stops early
	if err := host.ExecStream(ctx, runtimeName(d), load, r, io.Discard); err != nil {
		return errors.New("Copy failed while loading the data; the source is unchanged. Delete this database server and copy again")
	}
	return nil
}

// Views, triggers, routines and events run as the user who made them, whom the new server
// does not have. These are the only starts of a line mysqldump gives them.
var mysqlDefiner = regexp.MustCompile("^((?:CREATE |/\\*!\\d+ (?:CREATE\\*/ /\\*!\\d+ )?)DEFINER=)`(?:[^`]|``)*`@`(?:[^`]|``)*`")

var noAutoCreateUser = regexp.MustCompile(`,NO_AUTO_CREATE_USER|NO_AUTO_CREATE_USER,?`)

// mysqlDumpEdit makes the application user the definer of what a dump of the database from
// creates, and leaves out the SQL mode of MySQL 5.7 that MySQL 8 refuses. A dump names its
// database in one place: around a routine older than the database's default collation.
func mysqlDumpEdit(d store.DBInstance, from string) func([]byte) []byte {
	definer := []byte("${1}" + sqlIdentifier(d.Engine, d.Username) + "@`%`")
	alter, altered := []byte("ALTER DATABASE "+sqlIdentifier(d.Engine, from)+" "), []byte("ALTER DATABASE "+sqlIdentifier(d.Engine, d.DatabaseName)+" ")
	return func(line []byte) []byte {
		if rest, ok := bytes.CutPrefix(line, alter); ok {
			return append(bytes.Clone(altered), rest...)
		}
		if d.Engine == "mysql" && bytes.HasPrefix(line, []byte("/*!50003 SET sql_mode ")) {
			return noAutoCreateUser.ReplaceAll(line, nil)
		}
		return mysqlDefiner.ReplaceAll(line, definer)
	}
}

// lineEditor passes what is written through edit, which sees the start of each line. A line
// of data may be as long as a gigabyte, so no more than its start is kept.
type lineEditor struct {
	w      io.Writer
	edit   func([]byte) []byte
	head   []byte
	inside bool // past the start of a line
}

const lineHead = 2048

func (l *lineEditor) Write(p []byte) (int, error) {
	written := len(p)
	for len(p) > 0 {
		n := len(p)
		if !l.inside {
			n = min(n, lineHead-len(l.head))
		}
		end := bytes.IndexByte(p[:n], '\n')
		if end >= 0 {
			n = end + 1
		}
		if l.inside {
			if _, err := l.w.Write(p[:n]); err != nil {
				return 0, err
			}
			l.inside = end < 0
		} else {
			l.head = append(l.head, p[:n]...)
			if end >= 0 || len(l.head) == lineHead {
				if err := l.flush(); err != nil {
					return 0, err
				}
				l.inside = end < 0
			}
		}
		p = p[n:]
	}
	return written, nil
}

func (l *lineEditor) flush() error {
	if len(l.head) == 0 {
		return nil
	}
	_, err := l.w.Write(l.edit(l.head))
	l.head = l.head[:0]
	return err
}
