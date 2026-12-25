package dokploy

import (
	"slices"
)

// Only returns the snapshot with just the services named by sources (App.Source); without
// any it returns the snapshot as it is.
func (s Snapshot) Only(sources []string) Snapshot {
	if len(sources) == 0 {
		return s
	}
	out := Snapshot{Projects: make([]Project, 0, len(s.Projects))}
	for _, p := range s.Projects {
		p.Applications = onlyApplications(p.Applications, sources)
		p.Postgres = onlyDatabases("postgres", p.Postgres, sources)
		p.MySQL = onlyDatabases("mysql", p.MySQL, sources)
		p.MariaDB = onlyDatabases("mariadb", p.MariaDB, sources)
		p.Mongo = onlyDatabases("mongo", p.Mongo, sources)
		p.Redis = onlyDatabases("redis", p.Redis, sources)
		p.Compose = onlyStacks(p.Compose, sources)
		envs := make([]Environment, 0, len(p.Environments))
		for _, e := range p.Environments {
			e.Applications = onlyApplications(e.Applications, sources)
			e.Postgres = onlyDatabases("postgres", e.Postgres, sources)
			e.MySQL = onlyDatabases("mysql", e.MySQL, sources)
			e.MariaDB = onlyDatabases("mariadb", e.MariaDB, sources)
			e.Mongo = onlyDatabases("mongo", e.Mongo, sources)
			e.Redis = onlyDatabases("redis", e.Redis, sources)
			e.Compose = onlyStacks(e.Compose, sources)
			envs = append(envs, e)
		}
		p.Environments = envs
		out.Projects = append(out.Projects, p)
	}
	return out
}

func onlyApplications(list []Application, sources []string) []Application {
	var out []Application
	for _, a := range list {
		if source, err := sourceOf("application", a.ApplicationID, a.AppName, "", a.Name); err == nil && slices.Contains(sources, source) {
			out = append(out, a)
		}
	}
	return out
}

func onlyDatabases(engine string, list []Database, sources []string) []Database {
	var out []Database
	for _, db := range list {
		if source, err := sourceOf(engine, db.id(), db.AppName, "", db.Name); err == nil && slices.Contains(sources, source) {
			out = append(out, db)
		}
	}
	return out
}
