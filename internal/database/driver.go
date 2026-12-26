// Package database manages persistent database workloads through the executor seam.
package database

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"panel/internal/executor"
	"panel/internal/store"
)

type Engine struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Versions []string `json:"versions"`
	Port     int      `json:"port"`
}

// Versions are explicit supported lines, never a floating latest tag. Changing an
// instance's major version needs an upgrade workflow and is intentionally unavailable.
func Engines() []Engine {
	return []Engine{
		{"postgres", "PostgreSQL", []string{"18", "17", "16", "18" + vectorSuffix, "17" + vectorSuffix, "16" + vectorSuffix}, 5432},
		{"mysql", "MySQL", []string{"9.7", "8.4"}, 3306},
		{"mariadb", "MariaDB", []string{"11.8", "11.4", "10.11"}, 3306},
		{"redis", "Redis", []string{"8", "7"}, 6379},
	}
}

// vectorSuffix ends the PostgreSQL versions that come with the pgvector extension. It is a
// version and not an engine of its own: everything else about the instance is the same.
const vectorSuffix = "-pgvector"

// postgresVersion splits "18-pgvector" into 18 and true. The major is 0 for another version.
func postgresVersion(version string) (major int, vector bool) {
	number, vector := strings.CutSuffix(version, vectorSuffix)
	major, _ = strconv.Atoi(number)
	return major, vector
}

// Redis has one password and numbered databases, and no names to choose.
const (
	redisDatabase = "0"
	redisUser     = "default"
)

type Driver interface {
	Spec(store.DBInstance, map[string]string) executor.ContainerSpec
	Ready(context.Context, executor.CommandExecutor, string, store.DBInstance, map[string]string) error
	Initialize(context.Context, executor.CommandExecutor, string, store.DBInstance, map[string]string) error
}

func engineDriver(engine, version string) (Driver, error) {
	for _, e := range Engines() {
		if e.ID == engine && slices.Contains(e.Versions, version) {
			switch engine {
			case "postgres":
				return postgres{}, nil
			case "mysql":
				return mySQL{}, nil
			case "redis":
				return redis{}, nil
			}
			return mariaDB{}, nil
		}
	}
	return nil, fmt.Errorf("%w: choose a supported database engine and version", ErrInvalid)
}

type postgres struct{}

func (postgres) Spec(d store.DBInstance, c map[string]string) executor.ContainerSpec {
	major, vector := postgresVersion(d.Version)
	target := "/var/lib/postgresql/data"
	if major >= 18 {
		target = "/var/lib/postgresql"
	}
	image := "postgres:" + d.Version
	if vector {
		image = fmt.Sprintf("pgvector/pgvector:pg%d", major)
	}
	return executor.ContainerSpec{Image: image, Env: map[string]string{
		"POSTGRES_PASSWORD": c["root_password"], "POSTGRES_DB": d.DatabaseName,
	}, Mounts: []executor.Mount{{Volume: VolumeName(d.ID), Target: target}}}
}

func (postgres) Ready(ctx context.Context, ex executor.CommandExecutor, cid string, d store.DBInstance, c map[string]string) error {
	return ex.Exec(ctx, cid, executor.Command{
		Args: []string{"psql", "-h", "127.0.0.1", "-U", "postgres", "-d", "postgres", "-v", "ON_ERROR_STOP=1", "-c", "SELECT 1"},
		Env:  map[string]string{"PGPASSWORD": c["root_password"], "PGCONNECT_TIMEOUT": "3"},
	})
}

func (postgres) Initialize(ctx context.Context, ex executor.CommandExecutor, cid string, d store.DBInstance, c map[string]string) error {
	// Replayed after an interrupted provision. Names are validated, then also quoted.
	user := `"` + strings.ReplaceAll(d.Username, `"`, `""`) + `"`
	db := `"` + strings.ReplaceAll(d.DatabaseName, `"`, `""`) + `"`
	literal := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
	sql := "DO $$ BEGIN IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = " + literal(d.Username) + ") THEN CREATE ROLE " + user + " LOGIN; END IF; END $$;\n" +
		"ALTER ROLE " + user + " WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION PASSWORD " + literal(c["password"]) + ";\n" +
		"ALTER DATABASE " + db + " OWNER TO " + user + ";\n"
	if err := ex.Exec(ctx, cid, executor.Command{
		Args: []string{"psql", "-h", "127.0.0.1", "-U", "postgres", "-d", "postgres", "-v", "ON_ERROR_STOP=1"},
		Env:  map[string]string{"PGPASSWORD": c["root_password"], "PGCONNECT_TIMEOUT": "3"}, Input: sql,
	}); err != nil {
		return err
	}
	if _, vector := postgresVersion(d.Version); vector {
		return ex.Exec(ctx, cid, adminCommand(d, c, d.DatabaseName, createVector))
	}
	return nil
}

// Only a superuser may create the extension, so the application user finds it there. A dump
// brings its own, maybe in another schema, so it is dropped before one is loaded.
const (
	createVector = "CREATE EXTENSION IF NOT EXISTS vector;\n"
	dropVector   = "DROP EXTENSION IF EXISTS vector;\n"
)

type mariaDB struct{}

func (mariaDB) Spec(d store.DBInstance, c map[string]string) executor.ContainerSpec {
	return executor.ContainerSpec{Image: "mariadb:" + d.Version, Env: map[string]string{
		"MARIADB_ROOT_HOST":     "localhost",
		"MARIADB_ROOT_PASSWORD": c["root_password"], "MARIADB_DATABASE": d.DatabaseName,
		"MARIADB_USER": d.Username, "MARIADB_PASSWORD": c["password"],
	}, Mounts: []executor.Mount{{Volume: VolumeName(d.ID), Target: "/var/lib/mysql"}}}
}

func (mariaDB) Ready(ctx context.Context, ex executor.CommandExecutor, cid string, d store.DBInstance, c map[string]string) error {
	// Use the application login over TCP, not a temporary initialization server's socket.
	return ex.Exec(ctx, cid, executor.Command{
		Args: []string{"mariadb", "--protocol=tcp", "--host=127.0.0.1", "--connect-timeout=3", "--user=" + d.Username, "--database=" + d.DatabaseName, "-e", "SELECT 1"},
		Env:  map[string]string{"MYSQL_PWD": c["password"]},
	})
}

func (mariaDB) Initialize(context.Context, executor.CommandExecutor, string, store.DBInstance, map[string]string) error {
	return nil // The image creates the database and scoped application user on its first run.
}

// isMySQL tells whether an engine speaks MySQL's protocol and SQL: MySQL or MariaDB.
func isMySQL(engine string) bool { return engine == "mysql" || engine == "mariadb" }

// mysqlUserMax is the longest user name MySQL accepts; MariaDB takes longer ones.
const mysqlUserMax = 32

type mySQL struct{}

func (mySQL) Spec(d store.DBInstance, c map[string]string) executor.ContainerSpec {
	return executor.ContainerSpec{Image: "mysql:" + d.Version, Env: map[string]string{
		"MYSQL_ROOT_HOST":     "localhost",
		"MYSQL_ROOT_PASSWORD": c["root_password"], "MYSQL_DATABASE": d.DatabaseName,
		"MYSQL_USER": d.Username, "MYSQL_PASSWORD": c["password"],
	}, Command: []string{
		// As MariaDB ships it. There is no replica to feed a binary log to, and with one only
		// an administrator may create a trigger or a function. The performance schema alone
		// takes 200 MB.
		"--disable-log-bin", "--performance-schema=OFF", "--mysqlx=OFF",
	}, Mounts: []executor.Mount{{Volume: VolumeName(d.ID), Target: "/var/lib/mysql"}}}
}

func (mySQL) Ready(ctx context.Context, ex executor.CommandExecutor, cid string, d store.DBInstance, c map[string]string) error {
	// Over TCP for the same reason as MariaDB.
	return ex.Exec(ctx, cid, executor.Command{
		Args: []string{"mysql", "--protocol=tcp", "--host=127.0.0.1", "--connect-timeout=3", "--user=" + d.Username, "--database=" + d.DatabaseName, "-e", "SELECT 1"},
		Env:  map[string]string{"MYSQL_PWD": c["password"]},
	})
}

func (mySQL) Initialize(context.Context, executor.CommandExecutor, string, store.DBInstance, map[string]string) error {
	return nil // As for MariaDB.
}

type redis struct{}

// redisStart hands Redis its settings on standard input, so the password is in no file and
// in no process list. DEBUG, from inside the container only, is what loads a copy.
const redisStart = `exec docker-entrypoint.sh redis-server - <<EOF
appendonly yes
enable-debug-command local
requirepass $REDIS_PASSWORD
EOF`

func (redis) Spec(d store.DBInstance, c map[string]string) executor.ContainerSpec {
	return executor.ContainerSpec{Image: "redis:" + d.Version, Entrypoint: []string{"/bin/sh", "-c"}, Command: []string{redisStart},
		Env:    map[string]string{"REDIS_PASSWORD": c["password"]},
		Mounts: []executor.Mount{{Volume: VolumeName(d.ID), Target: "/data"}}}
}

// Ready also waits for the data to be loaded: Redis answers with an error until then.
func (redis) Ready(ctx context.Context, ex executor.CommandExecutor, cid string, _ store.DBInstance, c map[string]string) error {
	return ex.Exec(ctx, cid, redisCommand(c["password"], "PING"))
}

func (redis) Initialize(context.Context, executor.CommandExecutor, string, store.DBInstance, map[string]string) error {
	return nil
}

func redisCommand(password string, args ...string) executor.Command {
	return executor.Command{Args: append([]string{"redis-cli", "-e"}, args...), Env: map[string]string{"REDISCLI_AUTH": password}}
}

// engineName returns an engine's display name ("PostgreSQL"), or its ID if unknown.
func engineName(id string) string {
	for _, e := range Engines() {
		if e.ID == id {
			return e.Name
		}
	}
	return id
}
