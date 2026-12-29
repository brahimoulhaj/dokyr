package database

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"panel/internal/store"
)

// Connection exposes only the scoped application user, never the administrator.
func Connection(d store.DBInstance, creds map[string]string) map[string]string {
	port, scheme := 5432, "postgresql"
	switch d.Engine {
	case "mysql", "mariadb":
		port, scheme = 3306, "mysql"
	case "redis":
		port, scheme = 6379, "redis"
	}
	host := ContainerName(d.ID)
	u := url.URL{Scheme: scheme, User: url.UserPassword(d.Username, creds["password"]), Host: net.JoinHostPort(host, strconv.Itoa(port)), Path: "/" + d.DatabaseName}
	if d.Engine == "postgres" {
		u.RawQuery = "sslmode=disable"
	}
	return map[string]string{"HOST": host, "PORT": strconv.Itoa(port), "DATABASE": d.DatabaseName,
		"USERNAME": d.Username, "PASSWORD": creds["password"], "URL": u.String()}
}

// ErrStarting marks a reference to a database that is still being created: waiting a
// little makes it resolve, unlike a stopped or failed one.
var ErrStarting = errors.New("it is still starting")

// ErrReference marks a reference that names a database the app cannot be given.
var ErrReference = errors.New("this database reference cannot be used")

// dbRef is ${db.INSTANCE.FIELD}, the database an instance was created with, or
// ${db.INSTANCE.DATABASE.FIELD}, any database of it. Neither an instance's name nor a field
// has a dot, so a database's name may (serverName): it is what stands between the two.
var dbRef = regexp.MustCompile(`\$\{db\.([a-z][a-z0-9-]{0,47})(?:\.([A-Za-z0-9_][A-Za-z0-9_$.-]*))?\.([A-Z_]+)\}`)

// ResolveEnvironment resolves only references actually used, and only to databases the
// app can reach: those on its network, and those its team shares. Generated values are
// never re-expanded as templates.
func ResolveEnvironment(ctx context.Context, st *store.Store, projectID string, env map[string]string) (map[string]string, error) {
	return ResolveAppEnvironment(ctx, st, store.App{ProjectID: projectID}, env)
}

func ResolveAppEnvironment(ctx context.Context, st *store.Store, app store.App, env map[string]string) (map[string]string, error) {
	needed := false
	for _, value := range env {
		if strings.Contains(value, "${db.") {
			needed = true
			break
		}
	}
	if !needed {
		return env, nil
	}
	dbs, err := reachable(ctx, st, app)
	if err != nil {
		return nil, err
	}
	cache := map[string]map[string]string{}
	out := make(map[string]string, len(env))
	for key, value := range env {
		var refErr error
		out[key] = dbRef.ReplaceAllStringFunc(value, func(ref string) string {
			if refErr != nil {
				return ref
			}
			match := dbRef.FindStringSubmatch(ref)
			d, err := dbs.find(match[1], ref)
			if err != nil {
				refErr = err
				return ref
			}
			if d.Status == "provisioning" && d.DesiredState == store.StateRunning {
				refErr = fmt.Errorf("database %s must be running before deploying the app: %w", d.Name, ErrStarting)
				return ref
			}
			if d.Status != "running" || d.DesiredState != store.StateRunning {
				refErr = fmt.Errorf("database %s must be running before deploying the app", d.Name)
				return ref
			}
			name, field := match[2], match[3]
			if name == "" {
				name = d.DatabaseName
			}
			fields, ok := cache[d.ID+"."+name]
			if !ok {
				if err := usable(ctx, st, d, name, ref); err != nil {
					refErr = err
					return ref
				}
				creds, err := st.DBInstanceCredentials(ctx, d.ID)
				if err != nil {
					refErr = fmt.Errorf("database %s credentials could not be read", d.Name)
					return ref
				}
				named := d
				named.DatabaseName = name
				fields = Connection(named, creds)
				cache[d.ID+"."+name] = fields
			}
			val, ok := fields[field]
			if !ok {
				refErr = fmt.Errorf("unknown database connection field in %s", ref)
				return ref
			}
			return val
		})
		if refErr != nil {
			return nil, refErr
		}
		// An invalid database reference must not silently become an app credential.
		if strings.Contains(dbRef.ReplaceAllString(value, ""), "${db.") {
			return nil, fmt.Errorf("invalid database reference in variable %s", key)
		}
	}
	return out, nil
}

// usable tells whether an app may be given a database of an instance it reaches. A
// reference is for the instance's application user, whose password the app can have
// anyway: a database this user has no access to stays closed to apps, and no reference
// gives away the password of another user.
func usable(ctx context.Context, st *store.Store, d store.DBInstance, name, ref string) error {
	if name == d.DatabaseName {
		return nil // always the application user's; the catalog may not list it yet
	}
	catalog, err := st.DatabaseCatalog(ctx, d.ID)
	if err != nil {
		return fmt.Errorf("databases of %s could not be read", d.Name)
	}
	database := ""
	for _, db := range catalog.Databases {
		if db.Name == name {
			database = db.ID
		}
	}
	if database == "" {
		return fmt.Errorf("%w: the database server %s has no database %s (%s)", ErrReference, d.Name, name, ref)
	}
	for _, u := range catalog.Users {
		if !u.Initial {
			continue
		}
		for _, g := range catalog.Grants {
			if g.UserID == u.ID && g.DatabaseID == database {
				return nil
			}
		}
	}
	return fmt.Errorf("%w: the user %s has no access to database %s of %s; give it access under Databases & users (%s)", ErrReference, d.Username, name, d.Name, ref)
}
