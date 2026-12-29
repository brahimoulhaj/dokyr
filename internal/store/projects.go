package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"panel/internal/id"
)

// ErrConflict is returned when a write breaks a uniqueness rule or would orphan rows.
var ErrConflict = errors.New("store: conflict")

func conflict(err error) error {
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return ErrConflict
	}
	return err
}

func affected(res sql.Result, err error) error {
	if err != nil {
		return conflict(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

type scanner interface{ Scan(...any) error }

// ---- projects ----

type Project struct {
	NetworkPhase   string
	PrivateNetwork bool
	ID             string
	Name           string
	Description    string
	AppCount       int
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

const projectSelect = `SELECT p.id, p.name, p.description, p.private_network,p.network_phase,
	(SELECT COUNT(*) FROM apps a WHERE a.project_id = p.id), p.created_at, p.updated_at FROM projects p`

func scanProject(row scanner) (Project, error) {
	var p Project
	var created, updated string
	err := row.Scan(&p.ID, &p.Name, &p.Description, &p.PrivateNetwork, &p.NetworkPhase, &p.AppCount, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Project{}, ErrNotFound
	}
	p.CreatedAt, p.UpdatedAt = parseTime(created), parseTime(updated)
	return p, err
}

func (s *Store) CreateProject(ctx context.Context, name, description string) (Project, error) {
	return s.CreateProjectWithNetwork(ctx, name, description, true)
}

func (s *Store) CreateProjectWithNetwork(ctx context.Context, name, description string, private bool) (Project, error) {
	pid, ts := id.New(), now()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO projects (id, org_id, name, description, created_at, updated_at,private_network) VALUES (?, ?, ?, ?, ?, ?,?)`,
		pid, ownerOrg(ctx), name, description, ts, ts, private)
	if err != nil {
		return Project{}, conflict(err)
	}
	return s.GetProject(ctx, pid)
}

func (s *Store) GetProject(ctx context.Context, projectID string) (Project, error) {
	return scanProject(s.db.QueryRowContext(ctx, projectSelect+` WHERE p.id = ?`, projectID))
}

// ProjectNetwork returns the stable project key, or the empty key for legacy shared projects.
func (s *Store) ProjectNetwork(ctx context.Context, id string) (string, error) {
	var private bool
	err := s.db.QueryRowContext(ctx, "SELECT private_network FROM projects WHERE id = ?", id).Scan(&private)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil || !private {
		return "", err
	}
	return id, nil
}

// OwnNetwork tells whether new workloads can be put on a private network of the project: it
// has one, and is not moving to or from it.
func (p Project) OwnNetwork() bool { return p.PrivateNetwork && p.NetworkPhase == "" }

// ErrSharedNetwork refuses to put a workload of a private project network on the one of a
// project from before those, which the workloads of every team are on.
var ErrSharedNetwork = errors.New("store: that project is on the server's shared network")

// ChangeProjectNetwork compares the preflight against the latest state before
// committing. A concurrent deployment must never straddle a phase change.
func (s *Store) ChangeProjectNetwork(ctx context.Context, p Project, private bool, phase string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE projects SET private_network=?,network_phase=?,updated_at=?
 WHERE id=? AND private_network=? AND network_phase=?
 AND NOT EXISTS(SELECT 1 FROM deployments d JOIN apps a ON a.id=d.app_id WHERE a.project_id=projects.id AND d.status IN ('queued','running'))
 AND NOT EXISTS(SELECT 1 FROM db_operations o WHERE o.project_id=projects.id AND o.status IN ('queued','running'))
 AND NOT EXISTS(SELECT 1 FROM apps a WHERE a.project_id=projects.id AND a.pending_vpc=?)
 AND NOT EXISTS(SELECT 1 FROM db_instances d WHERE d.project_id=projects.id AND d.vpc IS NULL AND d.shared=1)`,
		private, phase, now(), p.ID, p.PrivateNetwork, p.NetworkPhase, ProjectVPC)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrConflict
	}
	return nil
}

// NetworkMigrationActive checks all tenants before a host-wide runtime change.
func (s *Store) NetworkMigrationActive(ctx context.Context) (bool, error) {
	var active bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM projects WHERE network_phase <> '')`).Scan(&active)
	return active, err
}

func (s *Store) ListProjects(ctx context.Context) ([]Project, error) {
	rows, err := s.db.QueryContext(ctx, projectSelect+` WHERE (? = '' OR p.org_id = ?) ORDER BY p.name COLLATE NOCASE`, inOrg(ctx)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Project{}
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) UpdateProject(ctx context.Context, projectID, name, description string) (Project, error) {
	err := affected(s.db.ExecContext(ctx,
		`UPDATE projects SET name = ?, description = ?, updated_at = ? WHERE id = ?`, name, description, now(), projectID))
	if err != nil {
		return Project{}, err
	}
	return s.GetProject(ctx, projectID)
}

// DeleteProject refuses with ErrConflict while the project still has workloads.
func (s *Store) DeleteProject(ctx context.Context, projectID string) error {
	err := affected(s.db.ExecContext(ctx,
		`DELETE FROM projects WHERE id = ? AND NOT EXISTS (SELECT 1 FROM apps WHERE project_id = ?)
        AND NOT EXISTS (SELECT 1 FROM db_instances WHERE project_id = ?)`, projectID, projectID, projectID))
	if errors.Is(err, ErrNotFound) {
		if _, getErr := s.GetProject(ctx, projectID); getErr == nil {
			return ErrConflict // it exists, so it was the apps that stopped the delete
		}
	}
	return err
}

// ---- apps ----

const (
	StateRunning = "running"
	StateStopped = "stopped"
)

type AppMount struct {
	Type     string `json:"type"`
	Source   string `json:"source"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"read_only"`
	Content  string `json:"content"`
}

// AppPort is a port the app publishes on the server, past the proxy: for what is not
// HTTP (SMTP, IMAP, a database reached from outside). Only an admin sets one.
type AppPort struct {
	HostPort      int    `json:"host_port"`
	ContainerPort int    `json:"container_port"`
	Protocol      string `json:"protocol"`          // tcp or udp
	HostIP        string `json:"host_ip,omitempty"` // empty = every interface
}

// AppProcess is an extra container of the app: the same image, environment, mounts and
// limits, with its own command, for a queue worker or a scheduler. It gets no traffic.
type AppProcess struct {
	Name    string `json:"name"`    // slug, unique inside the app; part of the container name
	Command string `json:"command"` // run by /bin/sh -c
}

type App struct {
	PendingVPC          *string
	VPC                 *string
	Mounts              []AppMount
	Processes           []AppProcess // started with every deployment, next to the main container
	Ports               []AppPort    // published on the server
	Aliases             []string     // extra names on the project network, next to the app's own
	Environment         map[string]string
	EnvMeta             map[string]EnvVarMeta // scope and secrecy of the variables that are not the default
	EnvOrder            []string              // the variables as their owner ordered them, comments between: see NormalizeEnvOrder
	ID                  string
	ProjectID           string
	Name                string
	SourceType          string
	Image               string
	DeployHook          bool     // the deploy webhook is on (its token is read with AppDeployHook)
	PushDeploy          bool     // an image on the built-in registry deploys when its tag is pushed; a Git app, when its branch is
	BranchCommit        string   // Git apps: the newest commit of the branch built or reported by a push; "" = not known
	WatchPaths          []string // Git apps: a push deploys only when it touches one of these patterns; empty = every push
	RegistryID          string   // registry an image app is pulled from with credentials; "" = public
	StartCommand        string   // replaces the image's entrypoint and command, run by /bin/sh -c; "" = the image's own
	RunAs               string   // user the container runs as, "1000:1000" or a name in the image; "" = the image's own
	Groups              []string // groups the user is in besides its own, by ID or name in the image
	Template            string   // id of the template the app was created from; "" = none
	DeployedConfig      string   // ConfigHash at the running deployment; "" = unknown
	Port                int
	PortAuto            bool // Port was not given: the next deployment takes the one the image declares
	CPULimit            float64
	MemoryMB            int64
	DesiredState        string
	CurrentDeploymentID string    // empty until the first successful deploy
	Git                 GitSource // set when SourceType is SourceGit
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

const appCols = `id, project_id, name, source_type, image, port, cpu_limit, memory_limit_mb,
	desired_state, COALESCE(current_deployment_id, ''),
	git_repository, git_branch, builder, build_context, dockerfile_path, COALESCE(git_source_id, ''), environment, created_at, updated_at, mounts, start_command, COALESCE(registry_id, ''), deploy_hook_hash IS NOT NULL, push_deploy, processes, environment_meta, environment_order, template, deployed_config, build_options, watch_paths, published_ports, aliases,vpc,pending_vpc, run_as, extra_groups, branch_commit, port_auto`

func (s *Store) scanApp(row scanner) (App, error) {
	var a App
	var environment, mounts, processes, envMeta, envOrder, buildOptions, watchPaths, ports, aliases, groups string
	var created, updated string
	err := row.Scan(&a.ID, &a.ProjectID, &a.Name, &a.SourceType, &a.Image, &a.Port, &a.CPULimit, &a.MemoryMB,
		&a.DesiredState, &a.CurrentDeploymentID,
		&a.Git.Repository, &a.Git.Branch, &a.Git.Builder, &a.Git.BuildContext, &a.Git.Dockerfile, &a.Git.ConnectionID, &environment, &created, &updated, &mounts, &a.StartCommand, &a.RegistryID, &a.DeployHook, &a.PushDeploy, &processes, &envMeta, &envOrder, &a.Template, &a.DeployedConfig, &buildOptions, &watchPaths, &ports, &aliases, &a.VPC, &a.PendingVPC, &a.RunAs, &groups, &a.BranchCommit, &a.PortAuto)
	if errors.Is(err, sql.ErrNoRows) {
		return App{}, ErrNotFound
	}
	if err != nil {
		return a, err
	}
	if a.Environment, err = s.openEnvironment(environment); err != nil {
		return a, fmt.Errorf("app %s environment: %w", a.ID, err)
	}
	if err := json.Unmarshal([]byte(mounts), &a.Mounts); err != nil {
		return a, err
	}
	if a.Mounts == nil {
		a.Mounts = []AppMount{}
	}
	if err := json.Unmarshal([]byte(processes), &a.Processes); err != nil {
		return a, err
	}
	if a.Processes == nil {
		a.Processes = []AppProcess{}
	}
	if err := json.Unmarshal([]byte(envMeta), &a.EnvMeta); err != nil {
		return a, fmt.Errorf("app %s environment flags: %w", a.ID, err)
	}
	a.EnvMeta = nonNilMeta(a.EnvMeta)
	a.EnvOrder = s.openEnvOrder(envOrder, a.Environment)
	if err := json.Unmarshal([]byte(buildOptions), &a.Git.Options); err != nil {
		return a, fmt.Errorf("app %s build options: %w", a.ID, err)
	}
	if err := json.Unmarshal([]byte(watchPaths), &a.WatchPaths); err != nil {
		return a, fmt.Errorf("app %s watch paths: %w", a.ID, err)
	}
	if a.WatchPaths == nil {
		a.WatchPaths = []string{}
	}
	if err := json.Unmarshal([]byte(ports), &a.Ports); err != nil {
		return a, fmt.Errorf("app %s ports: %w", a.ID, err)
	}
	if a.Ports == nil {
		a.Ports = []AppPort{}
	}
	if err := json.Unmarshal([]byte(aliases), &a.Aliases); err != nil {
		return a, fmt.Errorf("app %s aliases: %w", a.ID, err)
	}
	if a.Aliases == nil {
		a.Aliases = []string{}
	}
	if err := json.Unmarshal([]byte(groups), &a.Groups); err != nil {
		return a, fmt.Errorf("app %s groups: %w", a.ID, err)
	}
	if a.Groups == nil {
		a.Groups = []string{}
	}
	a.CreatedAt, a.UpdatedAt = parseTime(created), parseTime(updated)
	return a, err
}

// Deploy strategies. Rolling starts the new container next to the old one, so there is
// no gap. Recreate stops the old one first: two containers writing the same volume (a
// SQLite file, an upload directory) could corrupt it, so an app with a named volume or a
// bind mount always deploys this way, with a short gap.
const (
	StrategyRolling  = "rolling"
	StrategyRecreate = "recreate"
)

// Strategy is how the app deploys: recreate when it mounts a volume or a host directory,
// rolling otherwise. Inline files are written per deployment, so they do not count.
func (a App) Strategy() string {
	if len(a.Ports) > 0 {
		return StrategyRecreate // a host port is held by one container at a time
	}
	for _, m := range a.Mounts {
		if m.Type == "volume" || m.Type == "bind" {
			return StrategyRecreate
		}
	}
	return StrategyRolling
}

// Source types of an app.
const (
	SourceImage = "image" // a ready image pulled from a registry
	SourceGit   = "git"   // built from a Git repository on every deploy
)

// Builders of a Git app.
const (
	// BuilderAuto uses the Dockerfile when the repository has one at the configured path,
	// and Railpack otherwise. The default for new apps.
	BuilderAuto       = "auto"
	BuilderDockerfile = "dockerfile"
	BuilderRailpack   = "railpack"
	// BuilderNixpacks writes a Dockerfile with Nixpacks, then builds it like any other.
	BuilderNixpacks = "nixpacks"
	// BuilderBuildpacks builds with Cloud Native Buildpacks (pack) and a builder image.
	BuilderBuildpacks = "buildpacks"
	// BuilderStatic runs an optional build command and serves a folder with Caddy.
	BuilderStatic = "static"
)

// GitSource says where a Git app's code is and how it is built.
type GitSource struct {
	ConnectionID string // Git connection used to fetch a private repository; "" = public
	Repository   string // https URL of the repository
	Branch       string
	Builder      string // BuilderAuto, BuilderDockerfile or BuilderRailpack
	BuildContext string // folder inside the repository; "" = its root
	Dockerfile   string // path relative to the build context; with BuilderAuto, its presence picks the Dockerfile
	Options      BuildOptions
}

// Default images of the builders that take one.
const (
	DefaultBuildpacksBuilder = "heroku/builder:24" // amd64 and arm64
	DefaultStaticBuildImage  = "node:22-alpine"
)

// BuildOptions are the settings of the Nixpacks, Buildpacks and Static builders; the
// others ignore them. Empty fields take the builder's defaults.
type BuildOptions struct {
	// BuildCommand replaces the detected build step (Nixpacks) or builds the site (Static,
	// run in Image at the build context; empty = the files are served as they are).
	BuildCommand string `json:"build_command,omitempty"`
	// OutputDir is the folder Static serves, relative to the build context; "" = its root.
	OutputDir string `json:"output_dir,omitempty"`
	// SPA answers unknown paths with index.html (Static), for client-side routing.
	SPA bool `json:"spa,omitempty"`
	// Image is the builder image (Buildpacks) or the image the build command runs in (Static).
	Image string `json:"image,omitempty"`
}

// AppInput holds the fields a user can set on an app. Image is used by image apps and
// Git by Git apps; the other one is stored empty.
type AppInput struct {
	VPC          *string
	Mounts       []AppMount
	Processes    []AppProcess
	Ports        []AppPort
	Aliases      []string
	Environment  map[string]string
	EnvMeta      map[string]EnvVarMeta
	EnvOrder     []string
	Name         string
	SourceType   string
	Image        string
	RegistryID   string // image apps: private registry to pull from; "" = public
	Git          GitSource
	WatchPaths   []string // Git apps: patterns a push must touch to deploy; empty = every push
	StartCommand string
	RunAs        string
	Groups       []string
	Template     string // set at creation only; an update leaves it
	ImportSource string // set at creation only: see ImportedApps
	Port         int    // 0 = not given: see PortAuto
	PortAuto     bool
	CPULimit     float64
	MemoryMB     int64
}

// jsonList is the stored form of a list setting: "[]" when empty.
func jsonList[T any](v []T) string {
	if len(v) == 0 {
		return "[]"
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

// watchPathsJSON is the stored form of the watch paths: a JSON list, empty for an image app.
func watchPathsJSON(in AppInput) string {
	if in.SourceType != SourceGit || len(in.WatchPaths) == 0 {
		return "[]"
	}
	raw, err := json.Marshal(in.WatchPaths)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

// DefaultPort is the port of an app whose image does not say which one it listens on.
const DefaultPort = 80

// normalized empties the fields the source type does not use, and settles a port not given.
func (in AppInput) normalized() AppInput {
	if in.SourceType == SourceGit {
		in.Image, in.RegistryID = "", ""
	} else {
		in.SourceType, in.Git = SourceImage, GitSource{}
	}
	if in.Port == 0 {
		in.Port, in.PortAuto = DefaultPort, true
	}
	return in
}

// CreateApp adds an app to the project, with its deploy webhook on.
func (s *Store) CreateApp(ctx context.Context, projectID string, in AppInput) (App, error) {
	in = in.normalized()
	hook := NewDeployHookToken()
	sealedHook, err := s.sealHook(hook)
	if err != nil {
		return App{}, err
	}
	mounts, err := json.Marshal(in.Mounts)
	if err != nil {
		return App{}, err
	}
	processes, err := json.Marshal(append([]AppProcess{}, in.Processes...))
	if err != nil {
		return App{}, err
	}
	environment, err := s.sealEnvironment(in.Environment)
	if err != nil {
		return App{}, err
	}
	envMeta, err := json.Marshal(nonNilMeta(in.EnvMeta))
	if err != nil {
		return App{}, err
	}
	buildOptions, err := json.Marshal(in.Git.Options)
	if err != nil {
		return App{}, err
	}
	aid, ts := id.New(), now()
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO apps (id, project_id, name, source_type, image, port, cpu_limit, memory_limit_mb, desired_state,
			git_repository, git_branch, builder, build_context, dockerfile_path, git_source_id, environment, created_at, updated_at, mounts, start_command, registry_id, processes, environment_meta, environment_order, template, build_options, watch_paths, published_ports, aliases,vpc,import_source, run_as, extra_groups, port_auto, deploy_hook_hash, deploy_hook)
		SELECT ?, id, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), ?, ?, ?, ?, ?, NULLIF(?, ''), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ? FROM projects WHERE id = ?`,
		aid, in.Name, in.SourceType, in.Image, in.Port, in.CPULimit, in.MemoryMB, StateStopped,
		in.Git.Repository, in.Git.Branch, in.Git.Builder, in.Git.BuildContext, in.Git.Dockerfile, in.Git.ConnectionID, environment, ts, ts, string(mounts), in.StartCommand, in.RegistryID, string(processes), string(envMeta), sealEnvOrder(in.EnvOrder, in.Environment), in.Template, string(buildOptions), watchPathsJSON(in), jsonList(in.Ports), jsonList(in.Aliases), in.VPC, in.ImportSource, in.RunAs, jsonList(in.Groups), in.PortAuto, hookHash(hook), sealedHook, projectID)
	if err != nil {
		return App{}, conflict(err)
	}
	return s.GetApp(ctx, aid) // ErrNotFound when the project does not exist
}

func (s *Store) GetApp(ctx context.Context, appID string) (App, error) {
	return s.scanApp(s.db.QueryRowContext(ctx, `SELECT `+appCols+` FROM apps WHERE id = ?`, appID))
}

func (s *Store) AppExists(ctx context.Context, appID string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM apps WHERE id = ?`, appID).Scan(&n)
	return n > 0, err
}

func (s *Store) ListApps(ctx context.Context, projectID string) ([]App, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+appCols+` FROM apps WHERE project_id = ? ORDER BY name`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []App{}
	for rows.Next() {
		a, err := s.scanApp(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ImportedApp is an app that was imported from another platform.
type ImportedApp struct{ ID, Name, ProjectID string }

// ImportedApps lists the imported apps by their import source, in every project of the
// organisation: an app may have been imported into, or moved to, another one. Of several
// with one source, the one in projectID is taken.
func (s *Store) ImportedApps(ctx context.Context, projectID string) (map[string]ImportedApp, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT import_source, id, name, project_id FROM apps
		WHERE import_source <> '' AND project_id IN (SELECT id FROM projects WHERE org_id = (SELECT org_id FROM projects WHERE id = ?))
		ORDER BY project_id = ?, id DESC`, projectID, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]ImportedApp{}
	for rows.Next() {
		var source string
		var a ImportedApp
		if err := rows.Scan(&source, &a.ID, &a.Name, &a.ProjectID); err != nil {
			return nil, err
		}
		out[source] = a
	}
	return out, rows.Err()
}

// ErrAppBusy refuses to move an app during a deployment or a change of project network.
var ErrAppBusy = errors.New("store: app has a deployment in progress")

// movedConfig is the fingerprint of a deployment made for another project: it matches no
// settings, so the app asks to be deployed again.
const movedConfig = "moved"

// MoveApp puts the app in another project of its organisation. Routes, deployments and
// volumes belong to the app and follow it. A running container is left alone: it joins the
// new project's network, and gets its variables, with the next deployment.
func (s *Store) MoveApp(ctx context.Context, appID, projectID string) (App, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return App{}, err
	}
	defer tx.Rollback()
	a, err := s.scanApp(tx.QueryRowContext(ctx, `SELECT `+appCols+` FROM apps WHERE id = ?`, appID))
	if err != nil {
		return App{}, err
	}
	if a.ProjectID == projectID {
		return a, nil
	}
	var known, busy, private, exposed bool
	if err := tx.QueryRowContext(ctx, `SELECT
		EXISTS(SELECT 1 FROM projects WHERE id = ?2 AND org_id = (SELECT org_id FROM projects WHERE id = ?1)),
		EXISTS(SELECT 1 FROM projects WHERE id IN (?1, ?2) AND network_phase <> '') OR EXISTS(SELECT 1 FROM deployments WHERE app_id = ?3 AND status IN ('queued', 'running')),
		EXISTS(SELECT 1 FROM projects WHERE id IN (?1, ?2) AND private_network = 1),
		EXISTS(SELECT 1 FROM projects WHERE id = ?1 AND private_network = 1) AND EXISTS(SELECT 1 FROM projects WHERE id = ?2 AND private_network = 0)`, a.ProjectID, projectID, appID).Scan(&known, &busy, &private, &exposed); err != nil {
		return App{}, err
	}
	switch {
	case !known:
		return App{}, ErrNotFound
	case busy:
		return App{}, ErrAppBusy
	// Also with another network pending: that change can still be cancelled.
	case exposed && (a.VPC == nil || a.PendingVPC != nil && *a.PendingVPC == ProjectVPC):
		return App{}, ErrSharedNetwork
	}
	config := a.DeployedConfig
	if a.CurrentDeploymentID != "" && (a.VPC == nil && private || referencesProject(a.Environment)) {
		config = movedConfig
	}
	if err := affected(tx.ExecContext(ctx, `UPDATE apps SET project_id = ?, deployed_config = ?, updated_at = ? WHERE id = ?`, projectID, config, now(), appID)); err != nil {
		return App{}, conflict(err)
	}
	if err := tx.Commit(); err != nil {
		return App{}, err
	}
	return s.GetApp(ctx, appID)
}

// referencesProject tells whether a variable takes its value from the app's project.
func referencesProject(env map[string]string) bool {
	for _, v := range env {
		if strings.Contains(v, "${project.") || strings.Contains(v, "${app.") || strings.Contains(v, "${db.") {
			return true
		}
	}
	return false
}

func (s *Store) UpdateApp(ctx context.Context, appID string, in AppInput) (App, error) {
	in = in.normalized()
	mounts, err := json.Marshal(in.Mounts)
	if err != nil {
		return App{}, err
	}
	processes, err := json.Marshal(append([]AppProcess{}, in.Processes...))
	if err != nil {
		return App{}, err
	}
	environment, err := s.sealEnvironment(in.Environment)
	if err != nil {
		return App{}, err
	}
	envMeta, err := json.Marshal(nonNilMeta(in.EnvMeta))
	if err != nil {
		return App{}, err
	}
	buildOptions, err := json.Marshal(in.Git.Options)
	if err != nil {
		return App{}, err
	}
	err = affected(s.db.ExecContext(ctx, `
		UPDATE apps SET name = ?, source_type = ?, image = ?, port = ?, cpu_limit = ?, memory_limit_mb = ?,
			git_repository = ?, git_branch = ?, builder = ?, build_context = ?, dockerfile_path = ?,
			git_source_id = NULLIF(?, ''), environment = ?, updated_at = ?, mounts = ?, start_command = ?,
			registry_id = NULLIF(?, ''), processes = ?, environment_meta = ?, environment_order = ?, build_options = ?, watch_paths = ?,
			published_ports = ?, aliases = ?, run_as = ?, extra_groups = ?, port_auto = ?,
			branch_commit = CASE WHEN git_repository = ? AND git_branch = ? THEN branch_commit ELSE '' END
		WHERE id = ?`,
		in.Name, in.SourceType, in.Image, in.Port, in.CPULimit, in.MemoryMB,
		in.Git.Repository, in.Git.Branch, in.Git.Builder, in.Git.BuildContext, in.Git.Dockerfile, in.Git.ConnectionID, environment, now(), string(mounts), in.StartCommand, in.RegistryID, string(processes), string(envMeta), sealEnvOrder(in.EnvOrder, in.Environment), string(buildOptions), watchPathsJSON(in), jsonList(in.Ports), jsonList(in.Aliases), in.RunAs, jsonList(in.Groups), in.PortAuto, in.Git.Repository, in.Git.Branch, appID))
	if err != nil {
		return App{}, err
	}
	return s.GetApp(ctx, appID)
}

// SettlePort gives a deployment the port its image declares, and its app too while the port
// of the app is still automatic: one typed in the meantime stays.
func (s *Store) SettlePort(ctx context.Context, deploymentID string, port int) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `UPDATE apps SET port = ?, port_auto = 0
		WHERE port_auto = 1 AND id = (SELECT app_id FROM deployments WHERE id = ?)`, port, deploymentID); err != nil {
		return err
	}
	if err := affected(tx.ExecContext(ctx, `UPDATE deployments SET port = ? WHERE id = ?`, port, deploymentID)); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) SetAppDesiredState(ctx context.Context, appID, state string) error {
	return affected(s.db.ExecContext(ctx,
		`UPDATE apps SET desired_state = ?, updated_at = ? WHERE id = ?`, state, now(), appID))
}

// ConfigHash is a fingerprint of everything a deployment takes from the app's settings.
// Two apps' hashes mean nothing to each other; one app's tell whether its settings changed
// since a deployment. The name, the deploy webhook and what a Git branch now holds are not
// settings a deploy applies, and stay out.
func (a App) ConfigHash(check HealthCheck) string {
	raw, err := json.Marshal(struct {
		Source, Image, Registry, Start string
		Git                            GitSource
		Port                           int
		CPU                            float64
		Memory                         int64
		Env                            map[string]string
		Meta                           map[string]EnvVarMeta
		Mounts                         []AppMount
		Processes                      []AppProcess
		Check                          HealthCheck
		Ports                          []AppPort `json:",omitempty"`
		Aliases                        []string  `json:",omitempty"`
		RunAs                          string    `json:",omitempty"`
		Groups                         []string  `json:",omitempty"`
	}{a.SourceType, a.Image, a.RegistryID, a.StartCommand, a.Git, a.Port, a.CPULimit, a.MemoryMB,
		a.Environment, nonNilMeta(a.EnvMeta), append([]AppMount{}, a.Mounts...), append([]AppProcess{}, a.Processes...), check, a.Ports, a.Aliases, a.RunAs, a.Groups})
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// deployedV2 marks a deployed fingerprint that also covers the resolved variables.
const deployedV2 = "2:"

// DeployedFingerprint is what a deployment records of what it was made from: the app's own
// settings (ConfigHash) and, apart, the variables as the container got them, so a project
// variable, a database's address or another app's port that changed since shows too.
// Fingerprints recorded before this had the settings only; they keep being read.
func (a App) DeployedFingerprint(check HealthCheck, resolved map[string]string) string {
	return deployedV2 + a.ConfigHash(check) + ":" + envHash(resolved)
}

func envHash(env map[string]string) string {
	raw, err := json.Marshal(env) // keys sorted
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// SettingsChanged tells whether the app's own settings differ from those of the running
// deployment, and whether the deployment also recorded its resolved variables (then
// ValuesChanged can compare them).
func (a App) SettingsChanged(check HealthCheck) (changed, hasValues bool) {
	rest, ok := strings.CutPrefix(a.DeployedConfig, deployedV2)
	if !ok {
		return a.ConfigHash(check) != a.DeployedConfig, false
	}
	config, _, _ := strings.Cut(rest, ":")
	return a.ConfigHash(check) != config, true
}

// ValuesChanged tells whether the variables, resolved now, differ from the ones the
// running deployment was given.
func (a App) ValuesChanged(resolved map[string]string) bool {
	rest, ok := strings.CutPrefix(a.DeployedConfig, deployedV2)
	if !ok {
		return false
	}
	_, values, _ := strings.Cut(rest, ":")
	return envHash(resolved) != values
}

// SetAppDeployedConfig records the settings fingerprint of the deployment now running.
func (s *Store) SetAppDeployedConfig(ctx context.Context, appID, hash string) error {
	return affected(s.db.ExecContext(ctx, `UPDATE apps SET deployed_config = ? WHERE id = ?`, hash, appID))
}

// SetAppCurrentDeployment points the app at a deployment (empty clears it) and sets the
// desired state in the same statement, so the proxy never sees one without the other.
func (s *Store) SetAppCurrentDeployment(ctx context.Context, appID, deploymentID, state string) error {
	return affected(s.db.ExecContext(ctx,
		`UPDATE apps SET current_deployment_id = NULLIF(?, ''), desired_state = ?, updated_at = ? WHERE id = ?`,
		deploymentID, state, now(), appID))
}

// DeleteApp removes the app with its routes and deployments.
func (s *Store) DeleteApp(ctx context.Context, appID string) error {
	return affected(s.db.ExecContext(ctx, `DELETE FROM apps WHERE id = ?`, appID))
}

// TLS modes of a domain.
const (
	TLSAuto     = "auto"      // HTTPS with an automatic certificate; HTTP redirects to it
	TLSHTTPOnly = "http_only" // plain HTTP only, for a CDN that terminates TLS (Cloudflare Flexible)
)

// ValidTLSMode reports whether m is a TLS mode the proxy implements.
func ValidTLSMode(m string) bool { return m == TLSAuto || m == TLSHTTPOnly }

// Upstream is the address the proxy dials for a container on the shared network.
func Upstream(container string, port int) string {
	return net.JoinHostPort(container, strconv.Itoa(port))
}

func (a App) SwarmEligible() bool { return len(a.Mounts)+len(a.Ports)+len(a.Processes) == 0 }
func RuntimeKey(id string) string { return "app.runtime." + id }

type AppRuntime struct {
	Persistent    bool     `json:"persistent"`
	Locked        bool     `json:"locked"`
	DesiredHosts  []string `json:"desired_hosts"`
	Runtime       string   `json:"runtime"`
	RegistryImage bool     `json:"registry_image"`
	Service       string   `json:"-"`
	Hosts         []string `json:"hosts"`

	ID       string `json:"id"`
	Name     string `json:"name"`
	Eligible bool   `json:"eligible"`
	Swarm    bool   `json:"swarm"`
	Current  string `json:"current"`
}

// AppRuntimes keeps the server inventory independent of app credentials and logs.
func (s *Store) AppRuntimes(ctx context.Context) ([]AppRuntime, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT a.id,p.name || ' / ' || a.name,
 json_array_length(a.mounts)>0,
 EXISTS(SELECT 1 FROM json_each(a.mounts) m JOIN volume_homes v ON v.volume=json_extract(m.value,'$.source') WHERE json_extract(m.value,'$.type')='volume'),
 json_array_length(a.published_ports)+json_array_length(a.processes)=0 AND
 (json_array_length(a.mounts)=0 OR (a.source_type='image' AND NOT EXISTS(SELECT 1 FROM json_each(a.mounts) m WHERE json_extract(m.value,'$.type')!='volume'))),
 COALESCE(s.value,''),a.source_type='image',COALESCE(d.container_name,''),
 CASE WHEN d.id IS NULL THEN '' WHEN d.container_name LIKE 'swarm-app-%' THEN 'swarm' ELSE 'standalone' END
 FROM apps a JOIN projects p ON p.id=a.project_id
 LEFT JOIN deployments d ON d.id=a.current_deployment_id
 LEFT JOIN settings s ON s.key=? || a.id
 WHERE (?='' OR p.org_id=?) ORDER BY p.name,a.name`, RuntimeKey(""), OrgFrom(ctx), OrgFrom(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	apps := []AppRuntime{}
	for rows.Next() {
		var a AppRuntime
		if err := rows.Scan(&a.ID, &a.Name, &a.Persistent, &a.Locked, &a.Eligible, &a.Runtime, &a.RegistryImage, &a.Service, &a.Current); err != nil {
			return nil, err
		}
		a.Swarm = a.Eligible && a.Runtime != "" && a.Runtime != "standalone"
		apps = append(apps, a)
	}
	return apps, rows.Err()
}
