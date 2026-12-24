package database

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"panel/internal/brand"
	"panel/internal/executor"
	"panel/internal/store"
)

// CopySource is a PostgreSQL database that another platform runs on this server as a
// Swarm service.
type CopySource struct {
	Service  string
	Database string
	Username string
	Password string
}

// foreignHost finds and reads containers the panel does not manage.
type foreignHost interface {
	ServiceContainer(ctx context.Context, service string) (string, error)
	executor.CommandOutputExecutor
	executor.StreamExecutor
}

// sourceName keeps psql and pg_dump from reading a name as a connection string or an option.
var sourceName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,62}$`)

// copyRole owns what a copy loads until it is handed to the application user. It cannot
// log in, and exists only inside the transaction of the load.
const copyRole = brand.Slug + "_copy"

func (c CopySource) env() map[string]string {
	return map[string]string{"PGPASSWORD": c.Password, "PGCONNECT_TIMEOUT": "5"}
}

func (c CopySource) query(sql string) executor.Command {
	return executor.Command{Args: []string{"psql", "-X", "-A", "-t", "-h", "127.0.0.1", "-U", c.Username, "-d", c.Database, "-v", "ON_ERROR_STOP=1", "-c", sql}, Env: c.env()}
}

func (c CopySource) dump() executor.Command {
	return executor.Command{Args: []string{"pg_dump", "-h", "127.0.0.1", "-U", c.Username, "--no-owner", "--no-acl", "--no-tablespaces", "--no-publications", "--no-subscriptions", "--dbname", c.Database}, Env: c.env()}
}

// CopyPostgres creates an instance and fills it with a dump of src, which is only read.
// Without a version it takes the oldest supported one that is not older than the source.
// The notes say what the copy leaves out.
func (s *Service) CopyPostgres(ctx context.Context, src CopySource, in store.DBInstance) (d store.DBInstance, op store.DBOperation, notes []string, err error) {
	host, ok := s.ex.(foreignHost)
	if !ok {
		return d, op, nil, fmt.Errorf("%w: copying a database is unavailable on this server", ErrInvalid)
	}
	if !sourceName.MatchString(src.Service) || !sourceName.MatchString(src.Database) || !sourceName.MatchString(src.Username) {
		return d, op, nil, fmt.Errorf("%w: the source's service, database or user name cannot be used for a copy", ErrInvalid)
	}
	check, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cid, err := host.ServiceContainer(check, src.Service)
	if errors.Is(err, executor.ErrNotFound) {
		return d, op, nil, fmt.Errorf("%w: the source database is not running on this server; start it and try again", ErrInvalid)
	}
	if err != nil {
		return d, op, nil, err
	}
	out, err := host.ExecOutput(check, cid, src.query("SELECT current_setting('server_version_num')::int / 10000"))
	if err != nil {
		return d, op, nil, fmt.Errorf("%w: the source database did not accept its user and password", ErrInvalid)
	}
	major, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil || major < 10 {
		return d, op, nil, fmt.Errorf("%w: the source must be PostgreSQL 10 or newer", ErrInvalid)
	}
	in.Engine = "postgres"
	if in.Version == "" {
		in.Version = copyVersion(major)
	}
	if target, err := strconv.Atoi(in.Version); err != nil || target < major {
		return d, op, nil, fmt.Errorf("%w: the source runs PostgreSQL %d; choose the same version or a newer one", ErrInvalid, major)
	}
	if err = Validate(in); err != nil {
		return d, op, nil, err
	}
	if out, err = host.ExecOutput(check, cid, src.query("SELECT datname FROM pg_database WHERE NOT datistemplate AND datname NOT IN ('postgres', current_database()) ORDER BY 1")); err != nil {
		return d, op, nil, fmt.Errorf("%w: the source's databases could not be listed", ErrInvalid)
	}
	if others := lines(out); len(others) > 0 {
		notes = append(notes, fmt.Sprintf("Only the database %s is copied. The source also has: %s.", src.Database, strings.Join(others, ", ")))
	}

	root, err := password()
	if err != nil {
		return d, op, nil, err
	}
	app, err := password()
	if err != nil {
		return d, op, nil, err
	}
	if d, err = s.st.CreateDBInstance(ctx, in, map[string]string{"root_password": root, "password": app}); err != nil {
		return d, op, nil, err
	}
	if !s.acquire(d.ID) {
		return d, op, nil, ErrBusy
	}
	op, err = s.st.CreateDBOperationPayload(ctx, d, "create", "copy of "+src.Service, map[string]string{
		"copy_service": src.Service, "copy_database": src.Database, "copy_username": src.Username, "copy_password": src.Password,
	})
	if err != nil {
		s.release(d.ID)
		return d, op, nil, err
	}
	s.launch(op)
	return d, op, notes, nil
}

// copyVersion is the oldest supported PostgreSQL that can hold a dump of major, "" if none.
func copyVersion(major int) string {
	best := ""
	for _, e := range Engines() {
		if e.ID != "postgres" {
			continue
		}
		for _, v := range e.Versions { // newest first
			if n, _ := strconv.Atoi(v); n >= major {
				best = v
			}
		}
	}
	return best
}

// copyInto runs after the new instance is provisioned and running. Everything loads in one
// transaction: a failed copy leaves the new database empty, and never touches the source.
func (s *Service) copyInto(ctx context.Context, d store.DBInstance, src CopySource) error {
	host, ok := s.ex.(foreignHost)
	if !ok {
		return errors.New("Copy failed: streaming database commands are unavailable")
	}
	credentials, err := s.st.DBInstanceCredentials(ctx, d.ID)
	if err != nil {
		return errors.New("Copy failed: database credentials could not be read")
	}
	cid, err := host.ServiceContainer(ctx, src.Service)
	if err != nil {
		return errors.New("Copy failed: the source database is no longer running")
	}
	wanted, err := host.ExecOutput(ctx, cid, src.query("SELECT extname FROM pg_extension ORDER BY 1"))
	if err != nil {
		return errors.New("Copy failed: the source's extensions could not be listed")
	}
	available, err := host.ExecOutput(ctx, runtimeName(d), queryCommand(d, credentials, "postgres", "SELECT name FROM pg_available_extensions"))
	if err != nil {
		return errors.New("Copy failed: the new database's extensions could not be listed")
	}
	has := lines(available)
	missing := slices.DeleteFunc(lines(wanted), func(name string) bool { return slices.Contains(has, name) })
	if len(missing) > 0 {
		return fmt.Errorf("Copy failed: PostgreSQL %s here does not include these extensions of the source: %s. Delete this instance and import the database as an app instead", d.Version, strings.Join(missing, ", "))
	}

	// The whole dump first: a load must not commit half of one that broke off.
	spool, err := spoolDump(ctx, host, cid, src.dump())
	if err != nil {
		return err
	}
	defer spool.Close()
	sql, err := gzip.NewReader(spool)
	if err != nil {
		return errors.New("Copy failed: the dump could not be read back")
	}
	if err := host.ExecStream(ctx, runtimeName(d), copyLoadCommand(d, credentials), sql, io.Discard); err != nil {
		return errors.New("Copy failed while loading the data; the source is unchanged. Delete this instance and copy again")
	}
	return nil
}

// copyLoadCommand loads as a temporary superuser, for extensions only one may create, and
// hands what it made to the application user, who may then change its own tables.
func copyLoadCommand(d store.DBInstance, credentials map[string]string) executor.Command {
	cmd := adminCommand(d, credentials, d.DatabaseName, "")
	cmd.Args = append(cmd.Args, "--quiet", "--single-transaction",
		"-c", "CREATE ROLE "+copyRole+" SUPERUSER NOLOGIN",
		"-c", "SET SESSION AUTHORIZATION "+copyRole,
		"-f", "-",
		"-c", "RESET SESSION AUTHORIZATION",
		"-c", "REASSIGN OWNED BY "+copyRole+" TO "+pgIdentifier(d.Username),
		"-c", "DROP ROLE "+copyRole)
	return cmd
}

// spoolDump writes a dump, compressed, to a 0600 temporary file that is already unlinked,
// and returns it only when the dump ended well.
func spoolDump(ctx context.Context, host executor.StreamExecutor, cid string, cmd executor.Command) (*os.File, error) {
	f, err := os.CreateTemp("", brand.Slug+"-copy-*.sql.gz")
	if err != nil {
		return nil, errors.New("Copy failed: temporary storage is unavailable")
	}
	os.Remove(f.Name())
	z := gzip.NewWriter(f)
	limited := &dumpLimit{w: z, left: restoreLimit}
	err = host.ExecStream(ctx, cid, cmd, nil, limited)
	if limited.left < 0 {
		err = errors.New("Copy failed: the dump exceeds 20 GiB uncompressed")
	} else if err != nil {
		err = errors.New("Copy failed: the source could not be dumped; check it and the free disk space")
	} else if closeErr := z.Close(); closeErr != nil {
		err = errors.New("Copy failed: the dump could not be written; check the free disk space")
	} else if _, seekErr := f.Seek(0, io.SeekStart); seekErr != nil {
		err = errors.New("Copy failed: the dump could not be read back")
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// dumpLimit fails the write that goes past left, which then stays negative.
type dumpLimit struct {
	w    io.Writer
	left int64
}

func (l *dumpLimit) Write(p []byte) (int, error) {
	if l.left -= int64(len(p)); l.left < 0 {
		return 0, errors.New("dump too large")
	}
	return l.w.Write(p)
}

func lines(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == '\r' })
}

// SuggestInstance makes names Validate accepts out of another platform's.
func SuggestInstance(name, databaseName, username string) (instance, database, user string) {
	clean := func(raw string, sep byte, re *regexp.Regexp, fallback string) string {
		b := []byte(strings.ToLower(raw))
		for i, c := range b {
			if (c < 'a' || c > 'z') && (c < '0' || c > '9') {
				b[i] = sep
			}
		}
		s := strings.TrimLeft(string(b), "0123456789-_")
		s = strings.TrimRight(s[:min(len(s), 48)], "-_")
		if !re.MatchString(s) || reservedName(s) {
			return fallback
		}
		return s
	}
	return clean(name, '-', instanceName, "main"), clean(databaseName, '_', sqlName, "app"), clean(username, '_', sqlName, "app")
}
