// Package dokploy reads projects, applications, databases, domains, redirects, mounts
// and ports from a Dokploy server (via its REST API or an exported JSON snapshot) and
// converts them into Dokyr apps, routes and redirects for an in-place same-VPS switch:
//
//   - each application keeps its Git or Docker image source, builder, variables, mounts,
//     published ports, resource limits and domains;
//   - each managed database (Postgres, MySQL, MariaDB, MongoDB, Redis) becomes a stopped
//     image app that reuses Dokploy's existing Docker volume in place and keeps its
//     internal appName as a network alias so application connection strings keep working;
//   - domains and host-level redirects become Dokyr routes and redirects at cutover.
//
// What Dokyr cannot express directly is reported as a Note.
package dokploy

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"panel/internal/brand"
	"panel/internal/compose"
	"panel/internal/store"
)

// Note is one difference between Dokploy's configuration and Dokyr's (see compose.Note).
type Note = compose.Note

// MaxApps bounds one import.
const MaxApps = 100

// Snapshot is the normalized Dokploy state returned by Fetch or supplied directly.
type Snapshot struct {
	Projects []Project `json:"projects"`
}

// Project is one Dokploy project with its environments and resources.
type Project struct {
	ProjectID    string        `json:"projectId"`
	Name         string        `json:"name"`
	Description  string        `json:"description,omitempty"`
	Env          string        `json:"env,omitempty"`
	Environments []Environment `json:"environments,omitempty"`

	// Older Dokploy versions place services directly on the project without environments.
	Applications []Application `json:"applications,omitempty"`
	Postgres     []Database    `json:"postgres,omitempty"`
	MySQL        []Database    `json:"mysql,omitempty"`
	MariaDB      []Database    `json:"mariadb,omitempty"`
	Mongo        []Database    `json:"mongo,omitempty"`
	Redis        []Database    `json:"redis,omitempty"`
	Compose      []Compose     `json:"compose,omitempty"`
}

// Environment is one Dokploy environment inside a project.
type Environment struct {
	EnvironmentID string        `json:"environmentId"`
	Name          string        `json:"name"`
	IsDefault     bool          `json:"isDefault,omitempty"`
	Env           string        `json:"env,omitempty"`
	Applications  []Application `json:"applications,omitempty"`
	Postgres      []Database    `json:"postgres,omitempty"`
	MySQL         []Database    `json:"mysql,omitempty"`
	MariaDB       []Database    `json:"mariadb,omitempty"`
	Mongo         []Database    `json:"mongo,omitempty"`
	Redis         []Database    `json:"redis,omitempty"`
	Compose       []Compose     `json:"compose,omitempty"`
}

// Compose is a Dokploy Compose stack. Stacks are only reported: they are not converted.
type Compose struct {
	ComposeID string `json:"composeId"`
	Name      string `json:"name"`
	AppName   string `json:"appName"`
}

// Application is a Dokploy application from GET /api/application.one.
type Application struct {
	ApplicationID       string     `json:"applicationId"`
	Name                string     `json:"name"`
	AppName             string     `json:"appName"`
	Description         string     `json:"description,omitempty"`
	Env                 string     `json:"env,omitempty"`
	SourceType          string     `json:"sourceType"` // docker, git, github, gitlab, bitbucket, gitea, drop
	BuildType           string     `json:"buildType"`  // dockerfile, nixpacks, railpack, heroku_buildpacks, paketo_buildpacks, static
	DockerImage         string     `json:"dockerImage,omitempty"`
	RegistryURL         string     `json:"registryUrl,omitempty"`
	Username            string     `json:"username,omitempty"`
	CustomGitURL        string     `json:"customGitUrl,omitempty"`
	CustomGitBranch     string     `json:"customGitBranch,omitempty"`
	CustomGitBuildPath  string     `json:"customGitBuildPath,omitempty"`
	Repository          string     `json:"repository,omitempty"`
	Owner               string     `json:"owner,omitempty"`
	Branch              string     `json:"branch,omitempty"`
	GitlabRepository    string     `json:"gitlabRepository,omitempty"`
	GitlabOwner         string     `json:"gitlabOwner,omitempty"`
	GitlabBranch        string     `json:"gitlabBranch,omitempty"`
	GitlabPathNamespace string     `json:"gitlabPathNamespace,omitempty"`
	BitbucketRepository string     `json:"bitbucketRepository,omitempty"`
	BitbucketOwner      string     `json:"bitbucketOwner,omitempty"`
	BitbucketBranch     string     `json:"bitbucketBranch,omitempty"`
	GiteaRepository     string     `json:"giteaRepository,omitempty"`
	GiteaOwner          string     `json:"giteaOwner,omitempty"`
	GiteaBranch         string     `json:"giteaBranch,omitempty"`
	BuildPath           string     `json:"buildPath,omitempty"`
	Dockerfile          string     `json:"dockerfile,omitempty"`
	PublishDirectory    string     `json:"publishDirectory,omitempty"`
	IsStaticSpa         bool       `json:"isStaticSpa,omitempty"`
	Command             string     `json:"command,omitempty"`
	MemoryLimit         FlexNumber `json:"memoryLimit,omitempty"`
	CPULimit            FlexNumber `json:"cpuLimit,omitempty"`
	WatchPaths          []string   `json:"watchPaths,omitempty"`
	Mounts              []Mount    `json:"mounts,omitempty"`
	Ports               []Port     `json:"ports,omitempty"`
	Domains             []Domain   `json:"domains,omitempty"`
	Redirects           []Redirect `json:"redirects,omitempty"`
}

// Database is a Dokploy managed database (postgres, mysql, mariadb, mongo, redis).
type Database struct {
	Engine               string     `json:"engine,omitempty"` // filled by Fetch/Convert: postgres, mysql, mariadb, mongo, redis
	PostgresID           string     `json:"postgresId,omitempty"`
	MySQLID              string     `json:"mysqlId,omitempty"`
	MariaDBID            string     `json:"mariadbId,omitempty"`
	MongoID              string     `json:"mongoId,omitempty"`
	RedisID              string     `json:"redisId,omitempty"`
	Name                 string     `json:"name"`
	AppName              string     `json:"appName"`
	Description          string     `json:"description,omitempty"`
	DockerImage          string     `json:"dockerImage,omitempty"`
	DatabaseName         string     `json:"databaseName,omitempty"`
	DatabaseUser         string     `json:"databaseUser,omitempty"`
	DatabasePassword     string     `json:"databasePassword,omitempty"`
	DatabaseRootPassword string     `json:"databaseRootPassword,omitempty"`
	ExternalPort         int        `json:"externalPort,omitempty"`
	Env                  string     `json:"env,omitempty"`
	Command              string     `json:"command,omitempty"`
	MemoryLimit          FlexNumber `json:"memoryLimit,omitempty"`
	CPULimit             FlexNumber `json:"cpuLimit,omitempty"`
	Mounts               []Mount    `json:"mounts,omitempty"`
}

func (d Database) id() string {
	for _, s := range []string{d.PostgresID, d.MySQLID, d.MariaDBID, d.MongoID, d.RedisID} {
		if s != "" {
			return s
		}
	}
	return ""
}

// Mount is a Dokploy volume, bind, or inline file mount.
type Mount struct {
	Type       string `json:"type"` // volume, bind, file
	VolumeName string `json:"volumeName,omitempty"`
	HostPath   string `json:"hostPath,omitempty"`
	MountPath  string `json:"mountPath"`
	FilePath   string `json:"filePath,omitempty"`
	Content    string `json:"content,omitempty"`
}

// Port is a published container port in Dokploy.
type Port struct {
	PublishedPort int    `json:"publishedPort"`
	TargetPort    int    `json:"targetPort"`
	Protocol      string `json:"protocol,omitempty"`
}

// Domain is a Traefik domain route attached to a Dokploy application.
type Domain struct {
	Host            string `json:"host"`
	Port            int    `json:"port,omitempty"`
	Path            string `json:"path,omitempty"`
	HTTPS           bool   `json:"https,omitempty"`
	StripPath       bool   `json:"stripPath,omitempty"`
	CertificateType string `json:"certificateType,omitempty"`
}

// Redirect is a Traefik redirect rule attached to a Dokploy application.
type Redirect struct {
	Regex       string `json:"regex"`
	Replacement string `json:"replacement"`
	Permanent   bool   `json:"permanent,omitempty"`
}

// FlexNumber unmarshals a JSON number, numeric string, or null into a float64.
// Dokploy stores cpuLimit and memoryLimit as strings in Postgres/API responses.
type FlexNumber float64

func (n *FlexNumber) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" || s == `""` {
		*n = 0
		return nil
	}
	var f float64
	if err := json.Unmarshal(b, &f); err == nil {
		*n = FlexNumber(f)
		return nil
	}
	var str string
	if err := json.Unmarshal(b, &str); err != nil {
		return err
	}
	str = strings.TrimSpace(str)
	if str == "" {
		*n = 0
		return nil
	}
	f, err := strconv.ParseFloat(str, 64)
	if err != nil {
		return nil // non-numeric values (e.g. "none") are treated as unset
	}
	*n = FlexNumber(f)
	return nil
}

// Route is one Dokyr route derived from a Dokploy domain.
type Route struct {
	Hostname    string `json:"hostname"`
	Path        string `json:"path"`
	StripPrefix bool   `json:"strip_prefix"`
	TLSMode     string `json:"tls_mode"` // store.TLSAuto or store.TLSHTTPOnly
}

// HostRedirect is a hostname-to-hostname redirect derived from a Dokploy redirect rule.
type HostRedirect struct {
	Hostname string `json:"hostname"`
	Target   string `json:"target"`
}

// ProjectSummary describes one Dokploy project seen in the snapshot.
type ProjectSummary struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// App is one Dokploy application or database converted for Dokyr.
type App struct {
	ProjectName string `json:"project_name"`
	Kind        string `json:"kind"` // application, postgres, mysql, mariadb, mongo, redis
	Input       store.AppInput
	Web         bool
	Service     string    // Dokploy's Swarm service / container appName, to stop at cutover
	Source      string    // which Dokploy resource this is, the same on every import (see sourceOf)
	Database    *Database // the Dokploy database it was made from; nil for an application
	Routes      []Route
	Redirects   []HostRedirect
}

// Result is what a Dokploy snapshot becomes.
type Result struct {
	Projects []ProjectSummary
	Apps     []App
	Notes    []Note
}

var (
	appNameRe   = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$`)
	aliasRe     = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	envKeyRe    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	nonSlugRe   = regexp.MustCompile(`[^a-z0-9-]+`)
	multiDashRe = regexp.MustCompile(`-+`)
	dokployRef  = regexp.MustCompile(`\$\{\{\s*(project|environment)\.([A-Za-z_][A-Za-z0-9_.-]*)\s*\}\}`)
	hostRedirRe = regexp.MustCompile(`^\^?https\??://(?:\\?\[[^\]]+\]\??)?([A-Za-z0-9\\.-]+)/\(\.\*\)\$?$`)
)

// Existing is what the target Dokyr project already holds.
type Existing struct {
	Names    []string          // every app name in use
	Imported map[string]string // App.Source of an earlier import: the name its app has now
}

// namer gives each imported resource its app name.
type namer struct {
	used     map[string]bool
	imported map[string]string
}

// name keeps the name of a resource imported before. A new one never gets the name of
// another app: that app is not the same workload, however it is called.
func (n *namer) name(source, raw, fallback string, notes *[]Note) string {
	if name, ok := n.imported[source]; ok {
		return name
	}
	name := slugify(raw, fallback, n.used)
	if strings.TrimSpace(raw) != "" && name != raw {
		note(notes, name, compose.Check, "renamed from %q to %q to match Dokyr app naming rules.", raw, name)
	}
	return name
}

// sourceOf identifies a Dokploy resource across imports. Its own ID is unique on the
// Dokploy server; so is its appName. A snapshot that lacks both is refused: a display name
// can be used twice or pass to another workload, whose routes would then go to this app.
func sourceOf(kind, id, appName, project, name string) (string, error) {
	switch {
	case id != "":
		return "dokploy:" + kind + ":id:" + id, nil
	case strings.TrimSpace(appName) != "":
		return "dokploy:" + kind + ":app:" + strings.TrimSpace(appName), nil
	}
	return "", fmt.Errorf("%s %q in project %q has neither an ID nor an appName, so another import could not recognize it; add one of them to the snapshot", kind, name, project)
}

// Convert transforms a Dokploy snapshot into Dokyr apps, routes and redirects.
// When projectIDs is non-empty, only projects whose projectId or name matches are included.
func Convert(snap Snapshot, projectIDs []string, have Existing) (Result, error) {
	if len(snap.Projects) == 0 {
		return Result{}, errors.New("no projects found in Dokploy")
	}
	filter := map[string]bool{}
	for _, id := range projectIDs {
		if s := strings.TrimSpace(id); s != "" {
			filter[s] = true
		}
	}
	res := Result{
		Projects: make([]ProjectSummary, 0, len(snap.Projects)),
	}
	names := &namer{used: map[string]bool{}, imported: have.Imported}
	for _, name := range have.Names {
		names.used[name] = true
	}
	seen := map[string]bool{}
	first := func(source, name string) bool {
		if seen[source] {
			note(&res.Notes, name, compose.Skipped, "listed twice in Dokploy's data; only the first is imported.")
			return false
		}
		seen[source] = true
		return true
	}
	total := 0

	for _, proj := range snap.Projects {
		res.Projects = append(res.Projects, ProjectSummary{ID: proj.ProjectID, Name: proj.Name})
		if len(filter) > 0 && !filter[proj.ProjectID] && !filter[proj.Name] {
			continue
		}
		projEnv := parseDotEnv(proj.Env)
		envs := proj.Environments
		if len(envs) == 0 && (len(proj.Applications) > 0 || len(proj.Postgres) > 0 || len(proj.MySQL) > 0 || len(proj.MariaDB) > 0 || len(proj.Mongo) > 0 || len(proj.Redis) > 0 || len(proj.Compose) > 0) {
			envs = []Environment{{
				Name:         "production",
				Compose:      proj.Compose,
				Applications: proj.Applications,
				Postgres:     proj.Postgres,
				MySQL:        proj.MySQL,
				MariaDB:      proj.MariaDB,
				Mongo:        proj.Mongo,
				Redis:        proj.Redis,
			}}
		}
		for _, env := range envs {
			envVars := parseDotEnv(env.Env)
			for _, c := range env.Compose {
				note(&res.Notes, firstNonEmpty(c.Name, c.AppName, c.ComposeID), compose.Skipped, "Compose stack in project %s: not imported. Create it as a new app with its Compose file as the source.", proj.Name)
			}
			for _, a := range env.Applications {
				total++
				if total > MaxApps {
					return Result{}, fmt.Errorf("Dokploy has more than %d services; filter by project_ids to import in batches", MaxApps)
				}
				source, err := sourceOf("application", a.ApplicationID, a.AppName, proj.Name, a.Name)
				if err != nil {
					return Result{}, err
				}
				if !first(source, a.Name) {
					continue
				}
				if app, ok := convertApplication(proj.Name, source, a, projEnv, envVars, names, &res.Notes); ok {
					res.Apps = append(res.Apps, app)
				}
			}
			dbGroups := []struct {
				engine string
				list   []Database
			}{
				{"postgres", env.Postgres},
				{"mysql", env.MySQL},
				{"mariadb", env.MariaDB},
				{"mongo", env.Mongo},
				{"redis", env.Redis},
			}
			for _, g := range dbGroups {
				for _, db := range g.list {
					total++
					if total > MaxApps {
						return Result{}, fmt.Errorf("Dokploy has more than %d services; filter by project_ids to import in batches", MaxApps)
					}
					if db.Engine == "" {
						db.Engine = g.engine
					}
					source, err := sourceOf(db.Engine, db.id(), db.AppName, proj.Name, db.Name)
					if err != nil {
						return Result{}, err
					}
					if !first(source, db.Name) {
						continue
					}
					if app, ok := convertDatabase(proj.Name, source, db, projEnv, envVars, names, &res.Notes); ok {
						res.Apps = append(res.Apps, app)
					}
				}
			}
		}
	}
	if len(res.Apps) == 0 && len(res.Notes) == 0 {
		return res, errors.New("no applications or databases found to import")
	}
	return res, nil
}

func note(notes *[]Note, app, kind, format string, args ...any) {
	*notes = append(*notes, Note{App: app, Kind: kind, Text: fmt.Sprintf(format, args...)})
}

func slugify(raw, fallback string, used map[string]bool) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = nonSlugRe.ReplaceAllString(s, "-")
	s = multiDashRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		s = strings.ToLower(strings.TrimSpace(fallback))
		s = nonSlugRe.ReplaceAllString(s, "-")
		s = multiDashRe.ReplaceAllString(s, "-")
		s = strings.Trim(s, "-")
	}
	if s == "" {
		s = "app"
	}
	if len(s) > 40 {
		s = strings.TrimRight(s[:40], "-")
	}
	if !appNameRe.MatchString(s) {
		s = "app"
	}
	candidate := s
	for i := 2; used[candidate]; i++ {
		suffix := fmt.Sprintf("-%d", i)
		base := s
		if len(base)+len(suffix) > 40 {
			base = strings.TrimRight(base[:40-len(suffix)], "-")
		}
		candidate = base + suffix
	}
	used[candidate] = true
	return candidate
}

func convertApplication(projectName, source string, a Application, projEnv, envVars map[string]string, names *namer, notes *[]Note) (App, bool) {
	name := names.name(source, a.Name, a.AppName, notes)

	port := 0
	for _, d := range a.Domains {
		if d.Port > 0 && d.Port <= 65535 {
			port = d.Port
			break
		}
	}
	if port == 0 && len(a.Ports) > 0 && a.Ports[0].TargetPort > 0 && a.Ports[0].TargetPort <= 65535 {
		port = a.Ports[0].TargetPort
	}
	if port == 0 {
		port = 80
	}

	in := store.AppInput{
		Name:         name,
		ImportSource: source,
		Port:         port,
		StartCommand: strings.TrimSpace(a.Command),
		Environment:  map[string]string{},
		Mounts:       []store.AppMount{},
		CPULimit:     convertCPULimit(float64(a.CPULimit)),
		MemoryMB:     convertMemoryLimit(float64(a.MemoryLimit)),
	}

	// Preserve Dokploy's appName as a network alias so other services can reach it.
	if alias := strings.ToLower(strings.TrimSpace(a.AppName)); alias != "" {
		if aliasRe.MatchString(alias) && alias != brand.Slug && !strings.HasPrefix(alias, brand.Slug+"-") {
			in.Aliases = []string{alias}
		} else {
			note(notes, name, compose.Check, "Dokploy service name %q could not be added as a network alias; update services referencing it to use %q.", a.AppName, name)
		}
	}

	// Source & builder mapping.
	switch strings.ToLower(strings.TrimSpace(a.SourceType)) {
	case "docker", "":
		img := strings.TrimSpace(a.DockerImage)
		if img == "" {
			note(notes, name, compose.Skipped, "no Docker image configured.")
			return App{}, false
		}
		in.SourceType = store.SourceImage
		in.Image = img
		if a.Username != "" || a.RegistryURL != "" {
			note(notes, name, compose.Check, "uses private registry credentials on Dokploy: add the registry in Dokyr Settings -> Registries so pulls succeed.")
		}
	case "git", "github", "gitlab", "bitbucket", "gitea":
		repo, branch, ok := resolveGitSource(a)
		if !ok {
			note(notes, name, compose.Skipped, "Git source (%s) has no repository URL.", a.SourceType)
			return App{}, false
		}
		in.SourceType = store.SourceGit
		in.Git = store.GitSource{
			Repository:   repo,
			Branch:       branch,
			Builder:      mapBuilder(a.BuildType),
			BuildContext: cleanRepoPath(firstNonEmpty(a.BuildPath, a.CustomGitBuildPath)),
			Dockerfile:   cleanDockerfilePath(a.Dockerfile),
		}
		if in.Git.Builder == store.BuilderStatic {
			in.Git.Options.OutputDir = cleanRepoPath(a.PublishDirectory)
			in.Git.Options.SPA = a.IsStaticSpa
		}
		if len(a.WatchPaths) > 0 {
			for _, wp := range a.WatchPaths {
				if wp = strings.TrimSpace(wp); wp != "" && len(wp) <= 200 && len(in.WatchPaths) < 50 {
					in.WatchPaths = append(in.WatchPaths, wp)
				}
			}
		}
		if strings.ToLower(a.SourceType) != "git" || strings.HasPrefix(repo, "git@") {
			note(notes, name, compose.Check, "built from %s (%s): connect your Git provider or deploy key in Dokyr Settings -> Git if the repository is private.", a.SourceType, repo)
		}
	case "drop":
		// Uploaded archive in Dokploy: reuse the locally built Docker image on the VPS.
		if a.AppName == "" {
			note(notes, name, compose.Skipped, "uploaded archive app has no local image name.")
			return App{}, false
		}
		in.SourceType = store.SourceImage
		in.Image = a.AppName + ":latest"
		note(notes, name, compose.Check, "uploaded archive app: imported using its local Docker image %s on this VPS.", in.Image)
	default:
		note(notes, name, compose.Skipped, "unsupported Dokploy sourceType %q.", a.SourceType)
		return App{}, false
	}

	// Environment variables.
	applyEnv(name, a.Env, projEnv, envVars, in.Environment, notes)

	// Mounts.
	applyMounts(name, a.Mounts, &in.Mounts, notes)

	// Published ports.
	for _, p := range a.Ports {
		if p.PublishedPort < 1 || p.PublishedPort > 65535 || p.TargetPort < 1 || p.TargetPort > 65535 {
			note(notes, name, compose.Skipped, "invalid port mapping %d:%d.", p.PublishedPort, p.TargetPort)
			continue
		}
		proto := strings.ToLower(strings.TrimSpace(p.Protocol))
		if proto != "udp" {
			proto = "tcp"
		}
		in.Ports = append(in.Ports, store.AppPort{HostPort: p.PublishedPort, ContainerPort: p.TargetPort, Protocol: proto})
	}

	// Domains -> Routes.
	routes := []Route{}
	for _, d := range a.Domains {
		host := strings.ToLower(strings.TrimSpace(d.Host))
		if host == "" {
			continue
		}
		p := strings.TrimSpace(d.Path)
		if p == "" {
			p = "/"
		}
		tlsMode := store.TLSAuto
		if !d.HTTPS {
			tlsMode = store.TLSHTTPOnly
		}
		routes = append(routes, Route{
			Hostname:    host,
			Path:        p,
			StripPrefix: d.StripPath,
			TLSMode:     tlsMode,
		})
		if d.Port > 0 && d.Port != in.Port {
			note(notes, name, compose.Check, "domain %s targeted port %d, while the app uses port %d; verify the app port.", host, d.Port, in.Port)
		}
	}

	// Redirects -> HostRedirects (where representable).
	redirects := []HostRedirect{}
	for _, rd := range a.Redirects {
		if hr, ok := parseHostRedirect(rd); ok {
			redirects = append(redirects, hr)
		} else {
			note(notes, name, compose.Skipped, "regex redirect %q -> %q cannot be represented as a Dokyr host redirect; configure manually if needed.", rd.Regex, rd.Replacement)
		}
	}

	return App{
		ProjectName: projectName,
		Kind:        "application",
		Input:       in,
		Web:         len(routes) > 0,
		Service:     a.AppName,
		Source:      source,
		Routes:      routes,
		Redirects:   redirects,
	}, true
}

func convertDatabase(projectName, source string, db Database, projEnv, envVars map[string]string, names *namer, notes *[]Note) (App, bool) {
	name := names.name(source, db.Name, db.AppName, notes)

	var defaultImage, dataPath string
	var defaultPort int
	env := map[string]string{}
	startCmd := strings.TrimSpace(db.Command)

	switch db.Engine {
	case "postgres":
		defaultImage, defaultPort, dataPath = "postgres:16", 5432, "/var/lib/postgresql/data"
		if db.DatabaseName != "" {
			env["POSTGRES_DB"] = db.DatabaseName
		}
		if db.DatabaseUser != "" {
			env["POSTGRES_USER"] = db.DatabaseUser
		}
		if db.DatabasePassword != "" {
			env["POSTGRES_PASSWORD"] = db.DatabasePassword
		}
	case "mysql":
		defaultImage, defaultPort, dataPath = "mysql:8", 3306, "/var/lib/mysql"
		if db.DatabaseName != "" {
			env["MYSQL_DATABASE"] = db.DatabaseName
		}
		if db.DatabaseUser != "" {
			env["MYSQL_USER"] = db.DatabaseUser
		}
		if db.DatabasePassword != "" {
			env["MYSQL_PASSWORD"] = db.DatabasePassword
		}
		if db.DatabaseRootPassword != "" {
			env["MYSQL_ROOT_PASSWORD"] = db.DatabaseRootPassword
		}
	case "mariadb":
		defaultImage, defaultPort, dataPath = "mariadb:11", 3306, "/var/lib/mysql"
		if db.DatabaseName != "" {
			env["MARIADB_DATABASE"] = db.DatabaseName
		}
		if db.DatabaseUser != "" {
			env["MARIADB_USER"] = db.DatabaseUser
		}
		if db.DatabasePassword != "" {
			env["MARIADB_PASSWORD"] = db.DatabasePassword
		}
		if db.DatabaseRootPassword != "" {
			env["MARIADB_ROOT_PASSWORD"] = db.DatabaseRootPassword
		}
	case "mongo":
		defaultImage, defaultPort, dataPath = "mongo:7", 27017, "/data/db"
		if db.DatabaseUser != "" {
			env["MONGO_INITDB_ROOT_USERNAME"] = db.DatabaseUser
		}
		if db.DatabasePassword != "" {
			env["MONGO_INITDB_ROOT_PASSWORD"] = db.DatabasePassword
		}
	case "redis":
		defaultImage, defaultPort, dataPath = "redis:7", 6379, "/data"
		if db.DatabasePassword != "" {
			env["REDIS_PASSWORD"] = db.DatabasePassword
			if startCmd == "" {
				startCmd = "redis-server --requirepass " + shellQuote(db.DatabasePassword)
			}
		}
	default:
		note(notes, name, compose.Skipped, "unsupported database engine %q.", db.Engine)
		return App{}, false
	}

	img := strings.TrimSpace(db.DockerImage)
	if img == "" {
		img = defaultImage
	}

	// Merge custom env vars on top of engine defaults.
	applyEnv(name, db.Env, projEnv, envVars, env, notes)

	in := store.AppInput{
		Name:         name,
		ImportSource: source,
		SourceType:   store.SourceImage,
		Image:        img,
		Port:         defaultPort,
		StartCommand: startCmd,
		Environment:  env,
		Mounts:       []store.AppMount{},
		CPULimit:     convertCPULimit(float64(db.CPULimit)),
		MemoryMB:     convertMemoryLimit(float64(db.MemoryLimit)),
	}

	if alias := strings.ToLower(strings.TrimSpace(db.AppName)); alias != "" {
		if aliasRe.MatchString(alias) && alias != brand.Slug && !strings.HasPrefix(alias, brand.Slug+"-") {
			in.Aliases = []string{alias}
		} else {
			note(notes, name, compose.Check, "Dokploy database service name %q could not be added as a network alias; update connection strings to use %q.", db.AppName, name)
		}
	}

	// Mount existing Dokploy volumes/binds, plus the default Dokploy data volume (<appName>-data)
	// if no mount already targets the database data directory.
	applyMounts(name, db.Mounts, &in.Mounts, notes)
	hasDataMount := false
	for _, m := range in.Mounts {
		if m.Target == dataPath {
			hasDataMount = true
			break
		}
	}
	if !hasDataMount && db.AppName != "" {
		in.Mounts = append(in.Mounts, store.AppMount{
			Type:   "volume",
			Source: db.AppName + "-data",
			Target: dataPath,
		})
	}

	if db.ExternalPort > 0 && db.ExternalPort <= 65535 {
		in.Ports = append(in.Ports, store.AppPort{
			HostPort:      db.ExternalPort,
			ContainerPort: defaultPort,
			Protocol:      "tcp",
		})
	}

	note(notes, name, compose.Linked, "%s database imported as an image app reusing volume %s in place and answering as %q.", db.Engine, dataVolumeName(in.Mounts, dataPath), db.AppName)

	return App{
		ProjectName: projectName,
		Kind:        db.Engine,
		Input:       in,
		Web:         false,
		Service:     db.AppName,
		Source:      source,
		Database:    &db,
	}, true
}

func dataVolumeName(mounts []store.AppMount, dataPath string) string {
	for _, m := range mounts {
		if m.Target == dataPath {
			return m.Source
		}
	}
	return dataPath
}

func resolveGitSource(a Application) (repo, branch string, ok bool) {
	switch strings.ToLower(strings.TrimSpace(a.SourceType)) {
	case "git":
		repo = strings.TrimSpace(a.CustomGitURL)
		branch = firstNonEmpty(a.CustomGitBranch, a.Branch, "main")
	case "github":
		if a.Owner != "" && a.Repository != "" {
			repo = fmt.Sprintf("https://github.com/%s/%s.git", strings.Trim(a.Owner, "/"), strings.Trim(a.Repository, "/"))
		}
		branch = firstNonEmpty(a.Branch, "main")
	case "gitlab":
		ns := firstNonEmpty(a.GitlabPathNamespace, a.GitlabOwner, a.Owner)
		r := firstNonEmpty(a.GitlabRepository, a.Repository)
		if ns != "" && r != "" {
			repo = fmt.Sprintf("https://gitlab.com/%s/%s.git", strings.Trim(ns, "/"), strings.Trim(r, "/"))
		}
		branch = firstNonEmpty(a.GitlabBranch, a.Branch, "main")
	case "bitbucket":
		owner := firstNonEmpty(a.BitbucketOwner, a.Owner)
		r := firstNonEmpty(a.BitbucketRepository, a.Repository)
		if owner != "" && r != "" {
			repo = fmt.Sprintf("https://bitbucket.org/%s/%s.git", strings.Trim(owner, "/"), strings.Trim(r, "/"))
		}
		branch = firstNonEmpty(a.BitbucketBranch, a.Branch, "main")
	case "gitea":
		repo = strings.TrimSpace(a.CustomGitURL)
		branch = firstNonEmpty(a.GiteaBranch, a.Branch, "main")
	}
	return repo, branch, repo != ""
}

func mapBuilder(buildType string) string {
	switch strings.ToLower(strings.TrimSpace(buildType)) {
	case "dockerfile":
		return store.BuilderDockerfile
	case "nixpacks":
		return store.BuilderNixpacks
	case "railpack":
		return store.BuilderRailpack
	case "heroku_buildpacks", "paketo_buildpacks", "buildpacks":
		return store.BuilderBuildpacks
	case "static":
		return store.BuilderStatic
	default:
		return store.BuilderAuto
	}
}

func cleanRepoPath(p string) string {
	p = strings.TrimSpace(p)
	p = strings.TrimPrefix(p, "./")
	p = strings.TrimPrefix(p, "/")
	if p == "." {
		return ""
	}
	return p
}

func cleanDockerfilePath(p string) string {
	p = cleanRepoPath(p)
	if p == "" {
		return "Dockerfile"
	}
	return p
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

// convertCPULimit converts Dokploy's cpuLimit (nanocpus like 1000000000, or cores like 0.5)
// into Dokyr's core count (0..256).
func convertCPULimit(v float64) float64 {
	if v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	if v > 256 {
		v = v / 1e9
	}
	if v > 256 {
		return 256
	}
	return math.Round(v*100) / 100
}

// convertMemoryLimit converts Dokploy's memoryLimit (bytes like 536870912, or MiB)
// into Dokyr's MemoryMB (0 or >= 6).
func convertMemoryLimit(v float64) int64 {
	if v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	var mb int64
	if v > 1024*1024 {
		mb = int64(math.Round(v / (1024 * 1024)))
	} else {
		mb = int64(math.Round(v))
	}
	if mb < 6 {
		return 0
	}
	return mb
}

func applyEnv(appName, raw string, projEnv, envVars, dst map[string]string, notes *[]Note) {
	parsed := parseDotEnv(raw)
	keys := make([]string, 0, len(parsed))
	for k := range parsed {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !envKeyRe.MatchString(k) {
			note(notes, appName, compose.Skipped, "environment variable %q: names may only have letters, digits and underscores, and not start with a digit.", k)
			continue
		}
		val := dokployRef.ReplaceAllStringFunc(parsed[k], func(match string) string {
			sub := dokployRef.FindStringSubmatch(match)
			if len(sub) != 3 {
				return match
			}
			scope, refKey := sub[1], sub[2]
			if scope == "environment" {
				if v, ok := envVars[refKey]; ok {
					return v
				}
			}
			if v, ok := projEnv[refKey]; ok {
				return v
			}
			note(notes, appName, compose.Check, "variable %s references %s which was not found in Dokploy project/environment env.", k, match)
			return match
		})
		dst[k] = val
	}
}

func applyMounts(appName string, mounts []Mount, dst *[]store.AppMount, notes *[]Note) {
	seen := map[string]bool{}
	for _, m := range *dst {
		seen[m.Target] = true
	}
	for _, m := range mounts {
		target := strings.TrimSpace(m.MountPath)
		switch strings.ToLower(strings.TrimSpace(m.Type)) {
		case "volume":
			src := strings.TrimSpace(m.VolumeName)
			if target == "" || !path.IsAbs(target) || target == "/" {
				note(notes, appName, compose.Skipped, "volume mount %q: invalid container path %q.", src, target)
				continue
			}
			if src == "" {
				note(notes, appName, compose.Skipped, "volume mount at %s has no volumeName.", target)
				continue
			}
			target = path.Clean(target)
			if seen[target] {
				continue
			}
			seen[target] = true
			*dst = append(*dst, store.AppMount{Type: "volume", Source: src, Target: target})
		case "bind":
			src := strings.TrimSpace(m.HostPath)
			if target == "" || !path.IsAbs(target) || target == "/" || src == "" || !path.IsAbs(src) {
				note(notes, appName, compose.Skipped, "bind mount %q -> %q requires absolute paths.", src, target)
				continue
			}
			target = path.Clean(target)
			src = path.Clean(src)
			if seen[target] {
				continue
			}
			seen[target] = true
			*dst = append(*dst, store.AppMount{Type: "bind", Source: src, Target: target})
		case "file":
			fileTarget := target
			if fp := strings.TrimSpace(m.FilePath); fp != "" {
				if path.IsAbs(fp) {
					fileTarget = fp
				} else if target != "" && path.IsAbs(target) {
					fileTarget = path.Join(target, fp)
				}
			}
			if fileTarget == "" || !path.IsAbs(fileTarget) || fileTarget == "/" {
				note(notes, appName, compose.Skipped, "file mount has invalid path %q.", fileTarget)
				continue
			}
			fileTarget = path.Clean(fileTarget)
			if seen[fileTarget] {
				continue
			}
			seen[fileTarget] = true
			*dst = append(*dst, store.AppMount{Type: "file", Target: fileTarget, Content: m.Content})
		default:
			note(notes, appName, compose.Skipped, "unsupported mount type %q at %s.", m.Type, target)
		}
	}
}

// parseHostRedirect extracts a plain hostname-to-hostname redirect from a Traefik regex
// rule like ^https?://www\.example\.com/(.*) -> https://example.com/$1.
func parseHostRedirect(rd Redirect) (HostRedirect, bool) {
	m := hostRedirRe.FindStringSubmatch(strings.TrimSpace(rd.Regex))
	if len(m) != 2 {
		return HostRedirect{}, false
	}
	srcHost := strings.ToLower(strings.ReplaceAll(m[1], `\.`, `.`))
	if strings.ContainsAny(srcHost, `\()*+?[]{}^$|`) {
		return HostRedirect{}, false
	}
	rep := strings.TrimSpace(rd.Replacement)
	u, err := url.Parse(rep)
	if err != nil || u.Hostname() == "" {
		return HostRedirect{}, false
	}
	// Only accept pure host redirects (path must be empty, "/", or "/$1" / "/${1}").
	if !slices.Contains([]string{"", "/", "/$1", "/${1}"}, u.Path) {
		return HostRedirect{}, false
	}
	dstHost := strings.ToLower(u.Hostname())
	if srcHost == "" || dstHost == "" || srcHost == dstHost {
		return HostRedirect{}, false
	}
	return HostRedirect{Hostname: srcHost, Target: dstHost}, true
}

// parseDotEnv parses a Dokploy multi-line KEY=VALUE string.
func parseDotEnv(raw string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
			v = v[1 : len(v)-1]
		}
		if k != "" {
			out[k] = v
		}
	}
	return out
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
