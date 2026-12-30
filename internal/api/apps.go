package api

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"panel/internal/database"
	"panel/internal/deploy"
	"panel/internal/executor"
	"panel/internal/gitsource"
	"panel/internal/i18n"
	"panel/internal/proxy"
	"panel/internal/store"
)

// Deployer runs apps; *deploy.Service implements it.
type Deployer interface {
	Deploy(ctx context.Context, appID, trigger string) (store.Deployment, error)
	// DeployOrQueue deploys now, or once the operation in progress on the app ends.
	DeployOrQueue(ctx context.Context, appID, trigger string) (store.Deployment, bool, error)
	Start(ctx context.Context, appID string) error
	Stop(ctx context.Context, appID string) error
	Restart(ctx context.Context, appID string) error
	Remove(ctx context.Context, appID string) error
	// Cancel stops an unfinished deployment before it switches traffic.
	Cancel(deploymentID string) error
	// Rollback deploys an earlier deployment's image again, without a build.
	Rollback(ctx context.Context, deploymentID string) (store.Deployment, error)
	// RollbackTargets tells which of an app's deployments a rollback can return to.
	RollbackTargets(ctx context.Context, app store.App, deps []store.Deployment) (map[string]bool, error)
	RuntimeState(ctx context.Context, appID string) string
	// AppHealth is the monitor's last view of a running app; false when it is not watched.
	AppHealth(appID string) (deploy.AppHealth, bool)
	AppProblems(ctx context.Context) ([]store.AppRuntimeTarget, error)
	LogPath(dep store.Deployment) string
	// StreamLogs calls fn for each line of the app's current container until the stream
	// ends or ctx is cancelled.
	// With process, the lines are those of that extra process instead.
	StreamLogs(ctx context.Context, appID, process string, opts executor.LogOptions, fn func(executor.LogLine)) error
	// ProcessStates reports what the container of each extra process is doing.
	ProcessStates(ctx context.Context, app store.App) []deploy.ProcessState
	// NeedsRedeploy tells whether the app's settings, or a value its variables take from
	// the project, a database or another app, changed since the running deployment.
	NeedsRedeploy(ctx context.Context, app store.App) bool
	// SetMaxBuilds changes how many Git builds run at once.
	SetMaxBuilds(n int)
}

// SetDeployer connects the deploy service; without one, runtime actions answer 503.
func (s *Server) SetDeployer(d Deployer) { s.deployer = d }

var (
	appNameRe  = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$`)
	imageRe    = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._/:@-]{0,254}$`)
	branchRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,199}$`)
	repoPathRe = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,200}$`)
)

// ---- JSON shapes ----

type projectJSON struct {
	NetworkPhase   string    `json:"network_phase"`
	PrivateNetwork bool      `json:"private_network"`
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	Description    string    `json:"description"`
	AppCount       int       `json:"app_count"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

func toProjectJSON(p store.Project) projectJSON {
	return projectJSON{p.NetworkPhase, p.PrivateNetwork, p.ID, p.Name, p.Description, p.AppCount, p.CreatedAt, p.UpdatedAt}
}

type appJSON struct {
	PendingVPC *string `json:"pending_vpc"`
	VPC        *string `json:"vpc"`

	Mounts              []store.AppMount            `json:"mounts"`
	Processes           []store.AppProcess          `json:"processes"`
	ProcessStates       []deploy.ProcessState       `json:"process_states,omitempty"` // only on GET /api/apps/{id}
	Environment         map[string]string           `json:"environment"`              // without the secret values: those are never returned
	EnvironmentMeta     map[string]store.EnvVarMeta `json:"environment_meta"`         // scope and secrecy of the variables that are not runtime and plain
	EnvironmentOrder    []string                    `json:"environment_order"`        // variable names in their owner's order, "# comments" and "" blank lines between
	ID                  string                      `json:"id"`
	ProjectID           string                      `json:"project_id"`
	Name                string                      `json:"name"`
	SourceType          string                      `json:"source_type"`
	Image               string                      `json:"image"`
	RegistryID          string                      `json:"registry_id"`
	DeployHook          bool                        `json:"deploy_hook"`
	Port                int                         `json:"port"`
	PortAuto            bool                        `json:"port_auto"` // not given: read from the image by the next deployment
	CPULimit            float64                     `json:"cpu_limit"`
	MemoryLimitMB       int64                       `json:"memory_limit_mb"`
	DesiredState        string                      `json:"desired_state"`
	CurrentDeploymentID string                      `json:"current_deployment_id"`
	GitSourceID         string                      `json:"git_source_id"`
	GitRepository       string                      `json:"git_repository"`
	GitBranch           string                      `json:"git_branch"`
	Builder             string                      `json:"builder"`
	BuildContext        string                      `json:"build_context"`
	DockerfilePath      string                      `json:"dockerfile_path"`
	BuildOptions        store.BuildOptions          `json:"build_options"`
	WatchPaths          []string                    `json:"watch_paths"` // Git apps: a push deploys only when it touches one; empty = every push
	StartCommand        string                      `json:"start_command"`
	Ports               []store.AppPort             `json:"ports"`          // published on the server, past the proxy
	Aliases             []string                    `json:"aliases"`        // extra names on the project network
	RunAs               string                      `json:"run_as"`         // user of the container; "" = the image's own
	Groups              []string                    `json:"groups"`         // more groups for that user
	Template            string                      `json:"template"`       // id of the template the app was created from; "" = none
	Database            string                      `json:"database"`       // the engine of a database it runs that can move to the managed ones; "" = none
	NeedsRedeploy       bool                        `json:"needs_redeploy"` // settings changed since the running deployment; only on GET /api/apps/{id}
	Strategy            string                      `json:"strategy"`       // rolling or recreate, from the mounts
	PushDeploy          bool                        `json:"push_deploy"`    // image apps on the built-in registry: deploy when the tag is pushed
	RuntimeState        string                      `json:"runtime_state,omitempty"`
	LastDeployStatus    string                      `json:"last_deploy_status,omitempty"` // of the newest deployment; only when listing or getting apps
	LastDeployError     string                      `json:"last_deploy_error,omitempty"`
	LastDeployCause     *causeJSON                  `json:"last_deploy_cause,omitempty"` // why, when it is a known failure
	Health              *deploy.AppHealth           `json:"health,omitempty"`            // only on GET /api/apps/{id}, for a running app
	CreatedAt           time.Time                   `json:"created_at"`
	UpdatedAt           time.Time                   `json:"updated_at"`
}

func toAppJSON(a store.App) appJSON {
	engine := ""
	if image, ok := database.ReadImage(a.Image); ok && a.SourceType == store.SourceImage {
		engine = image.Engine
	}
	return appJSON{
		Database:   engine,
		PendingVPC: a.PendingVPC, VPC: a.VPC,
		Mounts:      a.Mounts,
		Processes:   a.Processes,
		Environment: store.VisibleEnvironment(a.Environment, a.EnvMeta), EnvironmentMeta: a.EnvMeta, EnvironmentOrder: a.EnvOrder,
		ID: a.ID, ProjectID: a.ProjectID, Name: a.Name, SourceType: a.SourceType, Image: a.Image, RegistryID: a.RegistryID, DeployHook: a.DeployHook, Port: a.Port, PortAuto: a.PortAuto,
		CPULimit: a.CPULimit, MemoryLimitMB: a.MemoryMB, DesiredState: a.DesiredState,
		CurrentDeploymentID: a.CurrentDeploymentID,
		GitSourceID:         a.Git.ConnectionID,
		GitRepository:       a.Git.Repository, GitBranch: a.Git.Branch, Builder: a.Git.Builder,
		BuildContext: a.Git.BuildContext, DockerfilePath: a.Git.Dockerfile, BuildOptions: a.Git.Options,
		StartCommand: a.StartCommand, Template: a.Template,
		Ports: a.Ports, Aliases: a.Aliases, RunAs: a.RunAs, Groups: a.Groups,
		WatchPaths: a.WatchPaths,
		Strategy:   a.Strategy(),
		PushDeploy: a.PushDeploy,
		CreatedAt:  a.CreatedAt, UpdatedAt: a.UpdatedAt,
	}
}

type deploymentJSON struct {
	ID            string     `json:"id"`
	AppID         string     `json:"app_id"`
	Status        string     `json:"status"`
	Trigger       string     `json:"trigger"`
	Image         string     `json:"image"`
	CommitSHA     string     `json:"commit_sha"`
	CommitMessage string     `json:"commit_message"`
	Port          int        `json:"port"`
	ContainerName string     `json:"container_name"`
	Error         string     `json:"error"`
	Cause         *causeJSON `json:"cause,omitempty"`         // what the error means, when it is a known one
	Attempts      int        `json:"attempts"`                // starts; above 1 when a panel restart interrupted it
	RollbackOf    string     `json:"rollback_of"`             // a rollback: the deployment returned to
	CanRollBack   bool       `json:"can_roll_back,omitempty"` // in an app's list: a rollback can return to it
	Phase         string     `json:"phase"`                   // the step it is in, or ended in
	StartedAt     *time.Time `json:"started_at"`
	FinishedAt    *time.Time `json:"finished_at"`
	CreatedAt     time.Time  `json:"created_at"`

	// Phases is the timeline: each step entered and when, then the final status. A step
	// lasts until the next entry; the last step of a running deployment, until now.
	Phases []store.PhaseEntry `json:"phases"`
}

// toDeploymentJSON is a deployment for a reader of the language lang.
func toDeploymentJSON(lang string, d store.Deployment) deploymentJSON {
	out := deploymentJSON{
		ID: d.ID, AppID: d.AppID, Status: d.Status, Trigger: d.Trigger, Image: d.Image, CommitSHA: d.CommitSHA, CommitMessage: d.CommitMessage, Port: d.Port,
		ContainerName: d.ContainerName, Error: d.Error, Cause: causeOf(lang, d.Error), Attempts: d.Attempts, RollbackOf: d.RollbackOf, CreatedAt: d.CreatedAt,
		Phase: d.Phase, Phases: d.Phases,
	}
	if out.Phases == nil {
		out.Phases = []store.PhaseEntry{}
	}
	if !d.StartedAt.IsZero() {
		out.StartedAt = &d.StartedAt
	}
	if !d.FinishedAt.IsZero() {
		out.FinishedAt = &d.FinishedAt
	}
	return out
}

type routeJSON struct {
	ID          string `json:"id"`
	Hostname    string `json:"hostname"` // where the route answers; "*.example.com" for every other name under example.com
	Path        string `json:"path"`
	AppID       string `json:"app_id"`
	AppName     string `json:"app_name"`
	ProjectID   string `json:"project_id"` // the app's
	ProjectName string `json:"project_name"`
	StripPrefix bool   `json:"strip_prefix"`
	TLSMode     string `json:"tls_mode"` // the hostname's: every route of a hostname has the same
	URL         string `json:"url"`      // what a browser opens: https:// (or http:// for an HTTP-only hostname), host, path
}

func toRouteJSON(r store.Route) routeJSON {
	scheme := "https://"
	if r.TLSMode == store.TLSHTTPOnly {
		scheme = "http://"
	}
	url := scheme + r.Hostname
	if r.Path != "/" {
		url += r.Path
	}
	return routeJSON{ID: r.ID, Hostname: r.Hostname, Path: r.Path, AppID: r.AppID, AppName: r.AppName,
		ProjectID: r.ProjectID, ProjectName: r.ProjectName, StripPrefix: r.StripPrefix, TLSMode: r.TLSMode, URL: url}
}

type eventJSON struct {
	ID         string    `json:"id"`
	Actor      string    `json:"actor"`
	Action     string    `json:"action"`
	TargetType string    `json:"target_type"`
	TargetID   string    `json:"target_id"`
	TargetName string    `json:"target_name"`
	Detail     string    `json:"detail"`
	CreatedAt  time.Time `json:"created_at"`
}

func mapSlice[T, U any](in []T, f func(T) U) []U {
	out := make([]U, len(in))
	for i, v := range in {
		out[i] = f(v)
	}
	return out
}

// ---- shared helpers ----

// storeError answers the usual store failures and reports whether it wrote a response.
func (s *Server) storeError(w http.ResponseWriter, what string, err error, conflictMsg string) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "not found")
	case errors.Is(err, store.ErrConflict):
		writeError(w, http.StatusConflict, "conflict", conflictMsg)
	default:
		s.internal(w, what, err)
	}
	return true
}

// audit records a mutating action. A failed audit write is logged, never returned: the
// action itself has already happened.
func (s *Server) audit(r *http.Request, action, targetType, targetID, targetName, detail string) {
	u := userFrom(r.Context())
	actor := u.Email
	if t := tokenFrom(r.Context()); t != nil {
		actor += " (token " + t.Name + ")"
	}
	err := s.store.AddEvent(r.Context(), store.Event{
		UserID: u.ID, Actor: actor, Action: action,
		TargetType: targetType, TargetID: targetID, TargetName: targetName, Detail: detail,
	})
	if err != nil {
		s.log.Error("record event", "action", action, "error", err)
	}
}

// applyProxy pushes the routing state to the proxy and reports whether it is live.
func (s *Server) applyProxy(ctx context.Context) bool {
	if s.proxy == nil {
		return true
	}
	if err := s.proxy.Apply(ctx); err != nil {
		s.log.Error("apply proxy config", "error", err)
		return false
	}
	return true
}

func invalid(w http.ResponseWriter, msg string) {
	writeError(w, http.StatusUnprocessableEntity, "invalid", msg)
}

// ---- projects ----

type projectEnvJSON struct {
	Environment map[string]string `json:"environment"`
	Order       []string          `json:"environment_order"` // names in their owner's order, "# comments" and "" blank lines between
	Inherit     bool              `json:"inherit"`           // every app gets them all, its own values winning
}

func (s *Server) handleGetProjectEnv(w http.ResponseWriter, r *http.Request) {
	env, inherit, err := s.store.ProjectEnvironment(r.Context(), r.PathValue("id"))
	if s.storeError(w, "project environment", err, "") {
		return
	}
	order, err := s.store.ProjectEnvOrder(r.Context(), r.PathValue("id"))
	if s.storeError(w, "project environment", err, "") {
		return
	}
	writeJSON(w, http.StatusOK, projectEnvJSON{Environment: env, Order: order, Inherit: inherit})
}

// handlePutProjectEnv replaces a project's shared variables. Running apps keep what they
// started with until they are deployed again.
func (s *Server) handlePutProjectEnv(w http.ResponseWriter, r *http.Request) {
	var in projectEnvJSON
	if !readJSON(w, r, &in) {
		return
	}
	if in.Environment == nil {
		in.Environment = map[string]string{}
	}
	if !validEnvironment(w, in.Environment) {
		return
	}
	if err := store.ValidateEnvOrder(in.Order); err != nil {
		invalid(w, err.Error())
		return
	}
	p, err := s.store.GetProject(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get project", err, "") {
		return
	}
	if in.Order == nil { // a client from before the order existed: keep the one there is
		if in.Order, err = s.store.ProjectEnvOrder(r.Context(), p.ID); s.storeError(w, "project environment", err, "") {
			return
		}
	}
	in.Order = store.NormalizeEnvOrder(in.Order, in.Environment)
	if err := s.store.SetProjectEnvironment(r.Context(), p.ID, in.Environment, in.Inherit); s.storeError(w, "project environment", err, "") {
		return
	}
	if err := s.store.SetProjectEnvOrder(r.Context(), p.ID, in.Order, in.Environment); s.storeError(w, "project environment", err, "") {
		return
	}
	s.audit(r, "project.environment", "project", p.ID, p.Name, "")
	writeJSON(w, http.StatusOK, in)
}

func validProject(w http.ResponseWriter, name, description string) bool {
	if name == "" || len(name) > 64 {
		invalid(w, "name must be 1 to 64 characters")
		return false
	}
	if len(description) > 500 {
		invalid(w, "description must be at most 500 characters")
		return false
	}
	return true
}

func (s *Server) handleListProjects(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListProjects(r.Context())
	if err != nil {
		s.internal(w, "list projects", err)
		return
	}
	sums, err := s.store.ProjectSummaries(r.Context())
	if err != nil {
		s.internal(w, "summarize projects", err)
		return
	}
	favorites, err := s.store.ProjectFavorites(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		s.internal(w, "list favorite projects", err)
		return
	}
	// The list shows counts and the latest deploy beside each project.
	type listed struct {
		projectJSON
		store.ProjectSummary
		Favorite bool `json:"favorite"` // the caller's own
	}
	out := make([]listed, 0, len(list))
	for _, p := range list {
		out = append(out, listed{toProjectJSON(p), sums[p.ID], favorites[p.ID]})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateProject(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PrivateNetwork *bool  `json:"private_network"`
		Name           string `json:"name"`
		Description    string `json:"description"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Name, in.Description = strings.TrimSpace(in.Name), strings.TrimSpace(in.Description)
	if !validProject(w, in.Name, in.Description) {
		return
	}
	private := in.PrivateNetwork == nil || *in.PrivateNetwork
	if !private && (!isAdmin(userFrom(r.Context())) || !userFrom(r.Context()).PlatformAdmin) {
		writeError(w, 403, "forbidden", "Only a platform administrator can select shared networking")
		return
	}
	p, err := s.store.CreateProjectWithNetwork(r.Context(), in.Name, in.Description, private)
	if s.storeError(w, "create project", err, "a project with this name already exists") {
		return
	}
	s.audit(r, "project.create", "project", p.ID, p.Name, "")
	writeJSON(w, http.StatusCreated, toProjectJSON(p))
}

func (s *Server) handleGetProject(w http.ResponseWriter, r *http.Request) {
	p, err := s.store.GetProject(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get project", err, "") {
		return
	}
	writeJSON(w, http.StatusOK, toProjectJSON(p))
}

func (s *Server) handleUpdateProject(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name        *string `json:"name"`
		Description *string `json:"description"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	p, err := s.store.GetProject(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get project", err, "") {
		return
	}
	if in.Name != nil {
		p.Name = strings.TrimSpace(*in.Name)
	}
	if in.Description != nil {
		p.Description = strings.TrimSpace(*in.Description)
	}
	if !validProject(w, p.Name, p.Description) {
		return
	}
	p, err = s.store.UpdateProject(r.Context(), p.ID, p.Name, p.Description)
	if s.storeError(w, "update project", err, "a project with this name already exists") {
		return
	}
	s.audit(r, "project.update", "project", p.ID, p.Name, "")
	writeJSON(w, http.StatusOK, toProjectJSON(p))
}

func (s *Server) SetProjectNetworkCleanup(remove func(context.Context, string) error) {
	s.removeProjectNetworks = remove
}

func (s *Server) handleDeleteProject(w http.ResponseWriter, r *http.Request) {
	p, err := s.store.GetProject(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get project", err, "") {
		return
	}
	err = s.store.DeleteProject(r.Context(), p.ID)
	if s.storeError(w, "delete project", err, "delete the project's apps and database servers first") {
		return
	}
	if s.removeProjectNetworks != nil {
		if err := s.removeProjectNetworks(r.Context(), p.ID); err != nil {
			s.log.Warn("clean up project network", "project", p.ID, "error", err)
		}
	}
	s.audit(r, "project.delete", "project", p.ID, p.Name, "")
	w.WriteHeader(http.StatusNoContent)
}

// ---- apps ----

// appFields is the JSON of the settable app fields. Every field is optional: a create
// starts from defaults, an update from the app as it is.
type appFields struct {
	Runtime     string              `json:"runtime"`
	Mounts      *[]store.AppMount   `json:"mounts"`
	Processes   *[]store.AppProcess `json:"processes"`
	Environment *map[string]string  `json:"environment"`
	// EnvironmentMeta marks variables as build-time or secret. A secret listed here
	// without a value in Environment keeps its stored value.
	EnvironmentMeta *map[string]store.EnvVarMeta `json:"environment_meta"`
	// EnvironmentOrder is the variables' order with the comments between them; not sent, the order stays.
	EnvironmentOrder *[]string           `json:"environment_order"`
	Name             *string             `json:"name"`
	SourceType       *string             `json:"source_type"`
	Image            *string             `json:"image"`
	RegistryID       *string             `json:"registry_id"`
	GitSourceID      *string             `json:"git_source_id"`
	GitRepository    *string             `json:"git_repository"`
	GitBranch        *string             `json:"git_branch"`
	Builder          *string             `json:"builder"`
	BuildContext     *string             `json:"build_context"`
	DockerfilePath   *string             `json:"dockerfile_path"`
	BuildOptions     *store.BuildOptions `json:"build_options"`
	WatchPaths       *[]string           `json:"watch_paths"`
	StartCommand     *string             `json:"start_command"`
	Ports            *[]store.AppPort    `json:"ports"`
	Aliases          *[]string           `json:"aliases"`
	RunAs            *string             `json:"run_as"`
	Groups           *[]string           `json:"groups"`
	Port             *int                `json:"port"`
	CPULimit         *float64            `json:"cpu_limit"`
	MemoryLimitMB    *int64              `json:"memory_limit_mb"`
}

// apply sets the fields present in f on in, trimmed, and fills Git defaults.
func (f appFields) apply(in store.AppInput) store.AppInput {
	str := func(dst *string, v *string) {
		if v != nil {
			*dst = strings.TrimSpace(*v)
		}
	}
	in.Environment, in.EnvMeta = store.MergeEnvironment(in.Environment, in.EnvMeta, f.Environment, f.EnvironmentMeta)
	if f.EnvironmentOrder != nil {
		in.EnvOrder = *f.EnvironmentOrder
	}
	if f.Mounts != nil {
		in.Mounts = *f.Mounts
	}
	if f.Processes != nil {
		in.Processes = make([]store.AppProcess, 0, len(*f.Processes))
		for _, p := range *f.Processes {
			in.Processes = append(in.Processes, store.AppProcess{Name: strings.TrimSpace(p.Name), Command: strings.TrimSpace(p.Command)})
		}
	}
	str(&in.Name, f.Name)
	str(&in.SourceType, f.SourceType)
	str(&in.Image, f.Image)
	str(&in.RegistryID, f.RegistryID)
	str(&in.Git.ConnectionID, f.GitSourceID)
	str(&in.Git.Repository, f.GitRepository)
	str(&in.Git.Branch, f.GitBranch)
	str(&in.Git.Builder, f.Builder)
	str(&in.Git.BuildContext, f.BuildContext)
	str(&in.Git.Dockerfile, f.DockerfilePath)
	if f.BuildOptions != nil {
		o := *f.BuildOptions
		o.BuildCommand, o.Image = strings.TrimSpace(o.BuildCommand), strings.TrimSpace(o.Image)
		o.OutputDir = cleanRepoPath(strings.TrimSpace(o.OutputDir))
		in.Git.Options = o
	}
	if f.WatchPaths != nil {
		in.WatchPaths = cleanWatchPaths(*f.WatchPaths)
	}
	str(&in.StartCommand, f.StartCommand)
	str(&in.RunAs, f.RunAs)
	if f.Groups != nil {
		in.Groups = make([]string, 0, len(*f.Groups))
		for _, g := range *f.Groups {
			in.Groups = append(in.Groups, strings.TrimSpace(g))
		}
	}
	if f.Ports != nil {
		in.Ports = make([]store.AppPort, 0, len(*f.Ports))
		for _, p := range *f.Ports {
			p.Protocol = strings.ToLower(strings.TrimSpace(p.Protocol))
			if p.Protocol == "" {
				p.Protocol = "tcp"
			}
			p.HostIP = strings.TrimSpace(p.HostIP)
			in.Ports = append(in.Ports, p)
		}
	}
	if f.Aliases != nil {
		in.Aliases = make([]string, 0, len(*f.Aliases))
		for _, a := range *f.Aliases {
			in.Aliases = append(in.Aliases, strings.ToLower(strings.TrimSpace(a)))
		}
	}
	if f.Port != nil {
		in.Port, in.PortAuto = *f.Port, *f.Port == 0
	}
	if f.CPULimit != nil {
		in.CPULimit = *f.CPULimit
	}
	if f.MemoryLimitMB != nil {
		in.MemoryMB = *f.MemoryLimitMB
	}
	if in.SourceType == "" {
		in.SourceType = store.SourceImage
	}
	if in.SourceType == store.SourceGit {
		if in.Git.Branch == "" {
			in.Git.Branch = "main"
		}
		if in.Git.Builder == "" {
			in.Git.Builder = store.BuilderAuto
		}
		if in.Git.Dockerfile == "" {
			in.Git.Dockerfile = "Dockerfile"
		}
		in.Git.BuildContext = cleanRepoPath(in.Git.BuildContext)
		in.Git.Dockerfile = cleanRepoPath(in.Git.Dockerfile)
	}
	return in
}

// cleanRepoPath tidies a path inside a repository: forward slashes, no leading "./" or
// trailing slash, and "" for the root.
func cleanRepoPath(p string) string {
	if p == "" {
		return ""
	}
	p = path.Clean(strings.TrimPrefix(p, "./"))
	if p == "." {
		return ""
	}
	return p
}

// validRepoPath accepts a relative path that stays inside the repository.
func validRepoPath(p string) bool {
	return repoPathRe.MatchString(p) && !path.IsAbs(p) && p != ".." && !strings.HasPrefix(p, "../")
}

// validGitURL accepts the https URL of a public repository, without credentials in it.
func validGitURL(raw string) bool {
	if len(raw) > 500 || strings.ContainsAny(raw, " \t\r\n") {
		return false
	}
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && u.Path != "" && u.Path != "/" &&
		u.RawQuery == "" && u.Fragment == ""
}

// validEnvironment checks variable names and sizes, for apps and projects alike.
func validEnvironment(w http.ResponseWriter, env map[string]string) bool {
	if len(env) > 500 {
		invalid(w, "at most 500 environment variables are allowed")
		return false
	}
	total := 0
	for _, key := range slices.Sorted(maps.Keys(env)) {
		value := env[key]
		total += len(key) + len(value)
		switch {
		case key == "":
			invalid(w, "an environment variable has no name")
			return false
		case len(key) > store.MaxEnvName:
			invalid(w, "an environment variable name is at most 256 characters")
			return false
		case !store.ValidEnvName(key):
			invalid(w, fmt.Sprintf("environment variable %q: use only letters, digits, underscores, dots and dashes, and start with a letter or an underscore", key))
			return false
		case strings.ContainsRune(value, 0):
			invalid(w, fmt.Sprintf("environment variable %s: the value cannot contain NUL", key))
			return false
		}
	}
	if total > 128*1024 {
		invalid(w, "environment variables must total at most 128 KiB")
		return false
	}
	return true
}

func validApp(w http.ResponseWriter, in store.AppInput) bool {
	if err := store.ValidateAppMounts(in.Mounts); err != nil {
		invalid(w, err.Error())
		return false
	}
	if err := store.ValidateAppProcesses(in.Processes); err != nil {
		invalid(w, err.Error())
		return false
	}
	if !validEnvironment(w, in.Environment) {
		return false
	}
	if err := store.ValidateEnvMeta(in.Environment, in.EnvMeta); err != nil {
		invalid(w, err.Error())
		return false
	}
	if err := store.ValidateEnvOrder(in.EnvOrder); err != nil {
		invalid(w, err.Error())
		return false
	}
	g := in.Git
	git := in.SourceType == store.SourceGit
	switch {
	case !appNameRe.MatchString(in.Name):
		invalid(w, "name must be 1 to 40 lowercase letters, digits or dashes, and not start or end with a dash")
	case in.SourceType != store.SourceImage && !git:
		invalid(w, "source_type must be image or git")
	case !git && (!imageRe.MatchString(in.Image) || strings.Contains(in.Image, "..")):
		invalid(w, "image must be an image reference like nginx:1.27 or ghcr.io/org/app:tag")
	case git && !validGitURL(g.Repository) && !gitsource.SSHRepo(g.Repository):
		invalid(w, "git_repository must be the https URL of a repository, like https://github.com/org/app.git, or its SSH URL with a deploy key")
	case git && (!branchRe.MatchString(g.Branch) || strings.Contains(g.Branch, "..") ||
		strings.HasSuffix(g.Branch, "/") || strings.HasSuffix(g.Branch, ".lock")):
		invalid(w, "git_branch must be a branch name like main or release/2.0")
	case git && !validBuilder(g.Builder):
		invalid(w, "builder must be auto, dockerfile, railpack, nixpacks, buildpacks or static")
	case git && (len(g.Options.BuildCommand) > 4096 || strings.ContainsRune(g.Options.BuildCommand, 0)):
		invalid(w, "build_options.build_command must be at most 4096 characters, without NUL")
	case git && g.Options.OutputDir != "" && !validRepoPath(g.Options.OutputDir):
		invalid(w, "build_options.output_dir must be a folder inside the build context, like dist or build/web")
	case git && g.Options.Image != "" && (!imageRe.MatchString(g.Options.Image) || strings.Contains(g.Options.Image, "..")):
		invalid(w, "build_options.image must be an image reference like heroku/builder:24 or node:22-alpine")
	case git && !validWatchPaths(in.WatchPaths):
		invalid(w, "watch_paths takes up to 50 patterns of paths inside the repository, like services/api/** or *.md, each at most 200 characters")
	case git && g.BuildContext != "" && !validRepoPath(g.BuildContext):
		invalid(w, "build_context must be a folder inside the repository, like . or services/api")
	case git && !validRepoPath(g.Dockerfile):
		invalid(w, "dockerfile_path must be a file inside the build context, like Dockerfile")
	case len(in.StartCommand) > 4096 || strings.ContainsRune(in.StartCommand, 0):
		invalid(w, "start_command must be at most 4096 characters, without NUL")
	case !store.ValidRunAs(in.RunAs):
		invalid(w, "run_as must be a user ID or name, with a group after a colon if needed, like 1000 or 1000:1000")
	case !store.ValidGroups(in.Groups):
		invalid(w, "groups takes up to 32 group IDs or names, like 988 or docker")
	case in.Port < 0 || in.Port > 65535:
		invalid(w, "port must be between 1 and 65535, or 0 to read it from the image")
	case portsProblem(in.Ports) != "":
		invalid(w, portsProblem(in.Ports))
	case aliasesProblem(in.Aliases) != "":
		invalid(w, aliasesProblem(in.Aliases))
	case in.CPULimit < 0 || in.CPULimit > 256:
		invalid(w, "cpu_limit must be between 0 (unlimited) and 256 cores")
	case in.MemoryMB < 0 || (in.MemoryMB > 0 && in.MemoryMB < 6):
		invalid(w, "memory_limit_mb must be 0 (unlimited) or at least 6")
	default:
		return true
	}
	return false
}

func (s *Server) handleListApps(w http.ResponseWriter, r *http.Request) {
	p, err := s.store.GetProject(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get project", err, "") {
		return
	}
	list, err := s.store.ListApps(r.Context(), p.ID)
	if err != nil {
		s.internal(w, "list apps", err)
		return
	}
	last, err := s.store.LastDeploys(r.Context(), p.ID)
	if err != nil {
		s.internal(w, "last deployments", err)
		return
	}
	writeJSON(w, http.StatusOK, mapSlice(list, func(a store.App) appJSON {
		out := appFor(userFrom(r.Context()), a)
		out.LastDeployStatus, out.LastDeployError = last[a.ID].Status, last[a.ID].Error
		out.LastDeployCause = causeOf(i18n.FromRequest(r), last[a.ID].Error)
		if s.deployer != nil {
			out.RuntimeState = s.deployer.RuntimeState(r.Context(), a.ID)
		}
		return out
	}))
}

func (s *Server) handleCreateApp(w http.ResponseWriter, r *http.Request) {
	var in struct {
		appFields
		VPC *string `json:"vpc"`
	}
	if !readJSON(w, r, &in) || !validVPC(w, in.VPC) {
		return
	}
	if !s.placeIn(w, r, r.PathValue("id"), &in.VPC) {
		return
	}
	input := in.apply(store.AppInput{VPC: in.VPC})
	if !validApp(w, input) || !s.mayChangeApp(w, r, store.AppInput{}, input) || !s.validGitSource(w, r, input) || !s.validRegistry(w, r, input) {
		return
	}
	a, err := s.store.CreateApp(r.Context(), r.PathValue("id"), input)
	if s.storeError(w, "create app", err, "an app with this name already exists in the project") {
		return
	}
	if !s.initialPlacement(w, r, a, in.Runtime) {
		_ = s.store.DeleteApp(context.WithoutCancel(r.Context()), a.ID)
		return
	}
	detail := a.Image
	if a.SourceType == store.SourceGit {
		detail = a.Git.Repository + " (" + a.Git.Branch + ")"
	}
	// New apps wait for their port to accept a connection; older ones keep the short wait.
	if err := s.store.SetAppHealthCheck(r.Context(), a.ID, store.DefaultHealthCheck()); err != nil {
		s.log.Error("default health check", "app", a.ID, "error", err)
	}
	s.audit(r, "app.create", "app", a.ID, a.Name, detail)
	writeJSON(w, http.StatusCreated, toAppJSON(a))
}

func (s *Server) handleGetApp(w http.ResponseWriter, r *http.Request) {
	a, err := s.store.GetApp(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get app", err, "") {
		return
	}
	last, err := s.store.AppLastDeploy(r.Context(), a.ID)
	if err != nil {
		s.internal(w, "last deployment", err)
		return
	}
	out := appFor(userFrom(r.Context()), a)
	out.LastDeployStatus, out.LastDeployError = last.Status, last.Error
	out.LastDeployCause = causeOf(i18n.FromRequest(r), last.Error)
	if s.deployer != nil {
		out.NeedsRedeploy = s.deployer.NeedsRedeploy(r.Context(), a)
		out.RuntimeState = s.deployer.RuntimeState(r.Context(), a.ID)
		if h, ok := s.deployer.AppHealth(a.ID); ok {
			out.Health = &h
		}
		out.ProcessStates = s.deployer.ProcessStates(r.Context(), a)
	}
	writeJSON(w, http.StatusOK, out)
}

// handleUpdateApp changes settings only. Source, port and limits take effect with the next
// deploy; the running container is left alone.
func (s *Server) handleUpdateApp(w http.ResponseWriter, r *http.Request) {
	var in appFields
	if !readJSON(w, r, &in) {
		return
	}
	a, err := s.store.GetApp(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get app", err, "") {
		return
	}
	saved := savedInput(a)
	input := in.apply(saved)
	if !validApp(w, input) || !s.mayChangeApp(w, r, saved, input) || !s.validGitSource(w, r, input) || !s.validRegistry(w, r, input) {
		return
	}
	a, err = s.store.UpdateApp(r.Context(), a.ID, input)
	if s.storeError(w, "update app", err, "an app with this name already exists in the project") {
		return
	}
	s.audit(r, "app.update", "app", a.ID, a.Name, "")
	writeJSON(w, http.StatusOK, toAppJSON(a))
}

// handleMoveApp puts the app in another project of its organisation. It keeps running as it
// is; needs_redeploy says when it must be deployed again to work in the new project.
func (s *Server) handleMoveApp(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ProjectID string `json:"project_id"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.ProjectID == "" {
		invalid(w, "select a project")
		return
	}
	a, err := s.store.MoveApp(r.Context(), r.PathValue("id"), in.ProjectID)
	if errors.Is(err, store.ErrAppBusy) {
		writeError(w, http.StatusConflict, "busy", "wait for the app's deployment to finish before moving it")
		return
	}
	if errors.Is(err, store.ErrSharedNetwork) {
		sharedNetwork(w)
		return
	}
	if s.storeError(w, "move app", err, "an app with this name already exists in that project") {
		return
	}
	s.audit(r, "app.project.update", "app", a.ID, a.Name, "project="+a.ProjectID)
	out := toAppJSON(a)
	if s.deployer != nil {
		out.NeedsRedeploy = s.deployer.NeedsRedeploy(r.Context(), a)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) cleanupAppNetwork(ctx context.Context, a store.App) {
	if s.removeProjectNetworks == nil || a.VPC == nil {
		return
	}
	if err := s.store.CleanupWorkloadNetwork(ctx, a.ProjectID, a.ID, a.VPC, s.removeProjectNetworks); err != nil {
		s.log.Warn("clean up app network", "error", err)
	}
}

func (s *Server) handleDeleteApp(w http.ResponseWriter, r *http.Request) {
	a, err := s.store.GetApp(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get app", err, "") {
		return
	}
	if s.deployer != nil {
		// Containers first: if this fails the app is still there to retry on.
		if s.deployError(w, "remove app containers", s.deployer.Remove(r.Context(), a.ID)) {
			return
		}
	}
	s.forgetAppMail(r.Context(), a.ID)
	if s.storeError(w, "delete app", s.store.DeleteApp(r.Context(), a.ID), "") {
		return
	}
	s.cleanupAppNetwork(r.Context(), a)
	s.audit(r, "app.delete", "app", a.ID, a.Name, "")
	s.applyProxy(r.Context()) // drops the app's routes; a failure is retried by the proxy supervisor
	w.WriteHeader(http.StatusNoContent)
}

// handleDeleteApps deletes several apps of one project at once. Being so much at a time,
// it asks for the password again, or a passkey. It answers 200 with the apps it could not delete: one
// failure does not stop the others.
func (s *Server) handleDeleteApps(w http.ResponseWriter, r *http.Request) {
	var in struct {
		AppIDs   []string `json:"app_ids"`
		Password string   `json:"password"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.AppIDs) == 0 || len(in.AppIDs) > 200 {
		writeError(w, http.StatusUnprocessableEntity, "validation_failed", "app_ids must name between 1 and 200 apps")
		return
	}
	// No password: a passkey confirmation made just before stands in for it, once.
	if in.Password == "" {
		if !s.confirmed.take(sessionHash(r)) {
			writeError(w, http.StatusUnauthorized, "confirm_required", "confirm with your password or a passkey")
			return
		}
	} else if !s.confirmLoginPassword(w, r, in.Password) {
		return
	}
	type failure struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Error string `json:"error"`
	}
	failed := []failure{}
	deleted := 0
	for _, id := range in.AppIDs {
		a, err := s.store.GetApp(r.Context(), id)
		// An app of another project is not found here: the list is this project's.
		if err != nil || a.ProjectID != r.PathValue("id") {
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				s.log.Error("get app", "error", err)
			}
			failed = append(failed, failure{ID: id, Error: "not found"})
			continue
		}
		if s.deployer != nil {
			// Containers first: if this fails the app is still there to retry on.
			if err := s.deployer.Remove(r.Context(), a.ID); err != nil {
				s.log.Error("remove app containers", "error", err)
				failed = append(failed, failure{ID: a.ID, Name: a.Name, Error: "the container host could not remove its containers; see the panel log"})
				continue
			}
		}
		s.forgetAppMail(r.Context(), a.ID)
		if err := s.store.DeleteApp(r.Context(), a.ID); err != nil {
			s.log.Error("delete app", "error", err)
			failed = append(failed, failure{ID: a.ID, Name: a.Name, Error: "could not be deleted; see the panel log"})
			continue
		}
		s.cleanupAppNetwork(r.Context(), a)
		s.audit(r, "app.delete", "app", a.ID, a.Name, "")
		deleted++
	}
	if deleted > 0 {
		s.applyProxy(r.Context()) // drops the apps' routes; a failure is retried by the proxy supervisor
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": deleted, "failed": failed})
}

// ---- runtime: deploy, start, stop, restart ----

// deployError answers failures of the deploy service and reports whether it wrote a response.
func (s *Server) deployError(w http.ResponseWriter, what string, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "not found")
	case errors.Is(err, deploy.ErrBusy):
		writeError(w, http.StatusConflict, "busy", err.Error())
	case errors.Is(err, deploy.ErrNotCancellable):
		writeError(w, http.StatusConflict, "not_cancellable", err.Error())
	case errors.Is(err, deploy.ErrNoRollback):
		writeError(w, http.StatusConflict, "no_rollback", err.Error())
	case errors.Is(err, deploy.ErrNotDeployed):
		writeError(w, http.StatusConflict, "not_deployed", "deploy the app first")
	default:
		s.log.Error(what, "error", err)
		writeError(w, http.StatusBadGateway, "runtime_error", "the container host could not complete the action; see the panel log")
	}
	return true
}

func (s *Server) requireDeployer(w http.ResponseWriter) bool {
	if s.deployer == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "the deploy service is not running")
		return false
	}
	return true
}

// handleDeploy starts a deployment and answers 202 at once; the client polls the
// deployment for its outcome.
func (s *Server) handleDeploy(w http.ResponseWriter, r *http.Request) {
	if !s.requireDeployer(w) {
		return
	}
	a, err := s.store.GetApp(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get app", err, "") {
		return
	}
	dep, err := s.deployer.Deploy(r.Context(), a.ID, "manual")
	if s.deployError(w, "deploy", err) {
		return
	}
	s.audit(r, "app.deploy", "app", a.ID, a.Name, dep.ID)
	writeJSON(w, http.StatusAccepted, toDeploymentJSON(i18n.FromRequest(r), dep))
}

func (s *Server) handleAppAction(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.requireDeployer(w) {
			return
		}
		a, err := s.store.GetApp(r.Context(), r.PathValue("id"))
		if s.storeError(w, "get app", err, "") {
			return
		}
		switch action {
		case "start":
			err = s.deployer.Start(r.Context(), a.ID)
		case "stop":
			err = s.deployer.Stop(r.Context(), a.ID)
		case "restart":
			err = s.deployer.Restart(r.Context(), a.ID)
		}
		if s.deployError(w, action+" app", err) {
			return
		}
		s.audit(r, "app."+action, "app", a.ID, a.Name, "")
		a, err = s.store.GetApp(r.Context(), a.ID)
		if s.storeError(w, "get app", err, "") {
			return
		}
		out := toAppJSON(a)
		out.RuntimeState = s.deployer.RuntimeState(r.Context(), a.ID)
		writeJSON(w, http.StatusOK, out)
	}
}

// ---- deployments ----

func (s *Server) handleListDeployments(w http.ResponseWriter, r *http.Request) {
	a, err := s.store.GetApp(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get app", err, "") {
		return
	}
	// Paged: ?page (from 1) and ?per_page (default 50, at most 100). The total goes in
	// X-Total-Count, so the body stays a plain list.
	q := r.URL.Query()
	perPage, _ := strconv.Atoi(q.Get("per_page"))
	if perPage <= 0 {
		perPage = 50
	}
	perPage = min(perPage, 100)
	page, _ := strconv.Atoi(q.Get("page"))
	page = max(page, 1)
	list, total, err := s.store.ListDeploymentsPage(r.Context(), a.ID, perPage, (page-1)*perPage)
	if err != nil {
		s.internal(w, "list deployments", err)
		return
	}
	w.Header().Set("X-Total-Count", strconv.Itoa(total))
	out := mapSlice(list, func(d store.Deployment) deploymentJSON { return toDeploymentJSON(i18n.FromRequest(r), d) })
	if s.deployer != nil {
		// Without the container host the list still shows; rollbacks are just not offered.
		targets, err := s.deployer.RollbackTargets(r.Context(), a, list)
		if err != nil {
			s.log.Warn("rollback targets", "app", a.ID, "error", err)
		}
		for i := range out {
			out[i].CanRollBack = targets[out[i].ID]
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// handleRollback deploys the image of an earlier deployment again and answers 202 with
// the new, queued deployment.
func (s *Server) handleRollback(w http.ResponseWriter, r *http.Request) {
	if !s.requireDeployer(w) {
		return
	}
	src, err := s.store.GetDeployment(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get deployment", err, "") {
		return
	}
	a, err := s.store.GetApp(r.Context(), src.AppID)
	if s.storeError(w, "get app", err, "") {
		return
	}
	dep, err := s.deployer.Rollback(r.Context(), src.ID)
	if s.deployError(w, "rollback", err) {
		return
	}
	detail := src.Image
	if src.CommitSHA != "" {
		detail = src.CommitSHA
	}
	s.audit(r, "app.rollback", "app", a.ID, a.Name, detail)
	writeJSON(w, http.StatusAccepted, toDeploymentJSON(i18n.FromRequest(r), dep))
}

// activeDeploymentJSON is a queued or running deployment with what the overview needs to
// name it and link to its app.
type activeDeploymentJSON struct {
	deploymentJSON
	AppName   string `json:"app_name"`
	ProjectID string `json:"project_id"`
}

// handleActiveDeployments lists the deployments queued or running across all apps, oldest first.
func (s *Server) handleActiveDeployments(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListUnfinishedDeployments(r.Context())
	if err != nil {
		s.internal(w, "list active deployments", err)
		return
	}
	out := make([]activeDeploymentJSON, 0, len(list))
	for _, d := range list {
		a, err := s.store.GetApp(r.Context(), d.AppID)
		if errors.Is(err, store.ErrNotFound) {
			continue // the app went away between the two reads
		}
		if err != nil {
			s.internal(w, "get app", err)
			return
		}
		out = append(out, activeDeploymentJSON{toDeploymentJSON(i18n.FromRequest(r), d), a.Name, a.ProjectID})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleGetDeployment(w http.ResponseWriter, r *http.Request) {
	d, err := s.store.GetDeployment(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get deployment", err, "") {
		return
	}
	writeJSON(w, http.StatusOK, toDeploymentJSON(i18n.FromRequest(r), d))
}

// handleCancelDeployment asks a queued or running deployment to stop. It answers at once
// (202) with the record as it stands; the status turns cancelled when the run notices.
func (s *Server) handleCancelDeployment(w http.ResponseWriter, r *http.Request) {
	if !s.requireDeployer(w) {
		return
	}
	d, err := s.store.GetDeployment(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get deployment", err, "") {
		return
	}
	if s.deployError(w, "cancel deployment", s.deployer.Cancel(d.ID)) {
		return
	}
	writeJSON(w, http.StatusAccepted, toDeploymentJSON(i18n.FromRequest(r), d))
}

// handleDeploymentLog returns the log so far as plain text. Live streaming comes with SSE.
func (s *Server) handleDeploymentLog(w http.ResponseWriter, r *http.Request) {
	d, err := s.store.GetDeployment(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get deployment", err, "") {
		return
	}
	var body []byte
	if s.deployer != nil && d.LogPath != "" {
		body, err = os.ReadFile(s.deployer.LogPath(d))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			s.internal(w, "read deployment log", err)
			return
		}
	}
	// The file is English; the panel's own lines are shown in the reader's language.
	if lang := i18n.FromRequest(r); lang != i18n.Default && len(body) > 0 {
		lines := strings.Split(string(body), "\n")
		for i, line := range lines {
			if ts, rest, ok := strings.Cut(line, " "); ok {
				if _, err := time.Parse(time.RFC3339Nano, ts); err == nil {
					lines[i] = ts + " " + logLine(lang, rest)
				}
			}
		}
		body = []byte(strings.Join(lines, "\n"))
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(body)
}

// ---- routes ----
//
// The panel routes traffic: a route sends a path of a hostname to an app. Hostnames are
// not added anywhere first and belong to no project; the DNS record is the user's to set,
// and the panel only reports whether it points here.

// proxyApplied answers with v, or 503 when the change is saved but the proxy is down.
func (s *Server) proxyApplied(w http.ResponseWriter, r *http.Request, status int, v any) {
	if !s.applyProxy(r.Context()) {
		writeError(w, http.StatusServiceUnavailable, "proxy_unavailable",
			"saved, but the proxy could not be updated; it is applied when the proxy is back")
		return
	}
	if v == nil {
		w.WriteHeader(status)
		return
	}
	writeJSON(w, status, v)
}

// handleListRoutes lists every route of the panel: the whole of what the proxy sends to apps.
func (s *Server) handleListRoutes(w http.ResponseWriter, r *http.Request) {
	routes, err := s.store.AllRoutes(r.Context())
	if err != nil {
		s.internal(w, "list routes", err)
		return
	}
	writeJSON(w, http.StatusOK, mapSlice(routes, toRouteJSON))
}

type routeInput struct {
	// Hostname is where the route answers: "shop.example.com", or "*.example.com" for
	// every name under example.com that no other hostname claims. An address is accepted
	// too ("https://shop.example.com/api"): its path is used when Path is empty.
	Hostname    string `json:"hostname"`
	Path        string `json:"path"`
	AppID       string `json:"app_id"`
	StripPrefix bool   `json:"strip_prefix"`
	TLSMode     string `json:"tls_mode"` // optional, for a hostname with no route yet: "auto" (default) or "http_only"
}

// splitAddress takes what someone typed for a route ("shop.example.com", "Shop.Example.com/api",
// "https://shop.example.com/api/") apart into a hostname and a path ("" when there is none).
func splitAddress(address string) (host, path string) {
	address = strings.TrimSpace(address)
	if i := strings.Index(address, "://"); i >= 0 {
		address = address[i+3:]
	}
	host, path, found := strings.Cut(address, "/")
	if found {
		path = "/" + path
	}
	return strings.TrimSuffix(strings.ToLower(host), "."), path
}

// validRoute normalizes the hostname and the path and checks that the hostname may be
// routed and the app exists. current is the route being changed, if any. It reports false
// after answering with the error.
func (s *Server) validRoute(w http.ResponseWriter, r *http.Request, in *routeInput, current *store.Route) bool {
	if in.TLSMode != "" && !store.ValidTLSMode(in.TLSMode) {
		invalid(w, `tls_mode must be "auto" or "http_only"`)
		return false
	}
	host, addressPath := splitAddress(in.Hostname)
	if strings.TrimSpace(in.Path) == "" {
		in.Path = addressPath
	}
	in.Hostname = host
	if err := proxy.ValidSiteHost(host); err != nil {
		invalid(w, "the domain must be a name like shop.example.com, or *.example.com for every other name under example.com (no port)")
		return false
	}
	if current == nil || current.Hostname != host {
		if s.hostReserved(w, r, host) {
			return false
		}
		if _, err := s.store.HostRedirect(r.Context(), host); err == nil {
			writeError(w, http.StatusConflict, "conflict", "this domain redirects to another; remove the redirect first")
			return false
		} else if !errors.Is(err, store.ErrNotFound) {
			s.internal(w, "check hostname", err)
			return false
		}
		// A hostname the panel used to answer on still receives its old session cookies.
		wildcard := proxy.IsWildcard(host)
		if msg, err := s.retiredHostProblem(r, strings.TrimPrefix(host, "*."), wildcard); err != nil {
			s.internal(w, "check hostname", err)
			return false
		} else if msg != "" {
			writeError(w, http.StatusForbidden, "forbidden", msg)
			return false
		}
	}
	path, ok := store.NormalizePath(in.Path)
	if !ok {
		invalid(w, "path must be / or a prefix like /api (letters, digits, - . _ ~ between slashes)")
		return false
	}
	in.Path = path
	if in.Path == "/" {
		in.StripPrefix = false
	}
	if _, err := s.store.GetApp(r.Context(), in.AppID); errors.Is(err, store.ErrNotFound) {
		invalid(w, "app_id must be an existing app")
		return false
	} else if err != nil {
		s.internal(w, "get app", err)
		return false
	}
	return true
}

// hostReserved answers 409 and reports true when host cannot be routed to an app: the
// panel or a built-in service answers on it.
func (s *Server) hostReserved(w http.ResponseWriter, r *http.Request, host string) bool {
	panelDomain, _, err := s.store.GetSetting(r.Context(), store.SettingPanelDomain)
	if err != nil {
		s.internal(w, "check hostname", err)
		return true
	}
	obs, err := s.store.GetObjectStoreSettings(r.Context())
	if err != nil {
		s.internal(w, "check hostname", err)
		return true
	}
	mailHost, err := s.mailHost(r.Context())
	if err != nil {
		s.internal(w, "check hostname", err)
		return true
	}
	switch {
	case host == panelDomain:
		writeError(w, http.StatusConflict, "conflict", "the panel itself uses this domain")
	case mailHost != "" && host == mailHost:
		writeError(w, http.StatusConflict, "conflict", "the mail server uses this domain")
	case host == s.registryDomain(r.Context()):
		writeError(w, http.StatusConflict, "conflict", "the built-in registry uses this domain")
	case obs.Domain != "" && host == obs.Domain:
		writeError(w, http.StatusConflict, "conflict", "the object storage uses this domain")
	default:
		return false
	}
	return true
}

// handleProxyAsk answers Caddy's on-demand TLS question: may a certificate be issued for
// ?domain=<name>? Only for a name one label under a routed wildcard that serves HTTPS.
// Caddy calls it without credentials; it gives away nothing a TLS handshake would not.
func (s *Server) handleProxyAsk(w http.ResponseWriter, r *http.Request) {
	name := strings.ToLower(strings.TrimSuffix(r.URL.Query().Get("domain"), "."))
	_, parent, _ := strings.Cut(name, ".")
	if proxy.ValidHost(name) != nil || parent == "" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	ok, err := s.store.WildcardServesTLS(r.Context(), parent)
	if err != nil {
		s.internal(w, "proxy ask", err)
		return
	}
	if !ok {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (in routeInput) store() store.RouteInput {
	return store.RouteInput{Hostname: in.Hostname, Path: in.Path, AppID: in.AppID, StripPrefix: in.StripPrefix, TLSMode: in.TLSMode}
}

func (s *Server) handleCreateRoute(w http.ResponseWriter, r *http.Request) {
	var in routeInput
	if !readJSON(w, r, &in) {
		return
	}
	if !s.validRoute(w, r, &in, nil) {
		return
	}
	rt, err := s.store.CreateRoute(r.Context(), in.store())
	if s.storeError(w, "create route", err, in.Hostname+" already has an app on "+in.Path) {
		return
	}
	s.audit(r, "route.add", "app", rt.AppID, rt.AppName, rt.Hostname+rt.Path)
	s.proxyApplied(w, r, http.StatusCreated, toRouteJSON(rt))
}

func (s *Server) handleUpdateRoute(w http.ResponseWriter, r *http.Request) {
	var in routeInput
	if !readJSON(w, r, &in) {
		return
	}
	rt, err := s.store.GetRoute(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get route", err, "") {
		return
	}
	if !s.validRoute(w, r, &in, &rt) {
		return
	}
	rt, err = s.store.UpdateRoute(r.Context(), rt.ID, in.store())
	if s.storeError(w, "update route", err, in.Hostname+" already has an app on "+in.Path) {
		return
	}
	s.audit(r, "route.update", "app", rt.AppID, rt.AppName, rt.Hostname+rt.Path)
	s.proxyApplied(w, r, http.StatusOK, toRouteJSON(rt))
}

func (s *Server) handleDeleteRoute(w http.ResponseWriter, r *http.Request) {
	rt, err := s.store.GetRoute(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get route", err, "") {
		return
	}
	if s.storeError(w, "delete route", s.store.DeleteRoute(r.Context(), rt.ID), "") {
		return
	}
	s.audit(r, "route.remove", "app", rt.AppID, rt.AppName, rt.Hostname+rt.Path)
	s.applyProxy(r.Context())
	w.WriteHeader(http.StatusNoContent)
}

// handleAppRoutes lists where an app is reachable.
func (s *Server) handleAppRoutes(w http.ResponseWriter, r *http.Request) {
	a, err := s.store.GetApp(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get app", err, "") {
		return
	}
	routes, err := s.store.AppRoutes(r.Context(), a.ID)
	if err != nil {
		s.internal(w, "list routes", err)
		return
	}
	writeJSON(w, http.StatusOK, mapSlice(routes, toRouteJSON))
}

// routedHost reads the {hostname} of the request and checks that it has routes; it
// reports false after answering 404.
func (s *Server) routedHost(w http.ResponseWriter, r *http.Request) (string, []store.Route, bool) {
	host := strings.ToLower(r.PathValue("hostname"))
	routes, err := s.store.HostRoutes(r.Context(), host)
	if err != nil {
		s.internal(w, "list routes", err)
		return "", nil, false
	}
	if len(routes) == 0 {
		writeError(w, http.StatusNotFound, "not_found", "no app is connected to this domain")
		return "", nil, false
	}
	return host, routes, true
}

// handleUpdateHost changes how a hostname is served: HTTPS with a certificate, or plain
// HTTP for a CDN that terminates TLS. It is one setting for all the routes of the hostname.
func (s *Server) handleUpdateHost(w http.ResponseWriter, r *http.Request) {
	var in struct {
		TLSMode string `json:"tls_mode"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !store.ValidTLSMode(in.TLSMode) {
		invalid(w, `tls_mode must be "auto" or "http_only"`)
		return
	}
	host, routes, ok := s.routedHost(w, r)
	if !ok {
		return
	}
	if routes[0].TLSMode != in.TLSMode {
		if s.storeError(w, "update hostname", s.store.SetHostTLS(r.Context(), host, in.TLSMode), "") {
			return
		}
		s.audit(r, "domain.tls", "domain", host, host, in.TLSMode)
	}
	s.proxyApplied(w, r, http.StatusOK, map[string]string{"hostname": host, "tls_mode": in.TLSMode})
}

// handleDeleteHost removes every route of a hostname: the panel stops answering on it.
func (s *Server) handleDeleteHost(w http.ResponseWriter, r *http.Request) {
	host, routes, ok := s.routedHost(w, r)
	if !ok {
		return
	}
	if s.storeError(w, "delete hostname", s.store.DeleteHost(r.Context(), host), "") {
		return
	}
	s.audit(r, "domain.delete", "domain", host, host, strconv.Itoa(len(routes))+" routes")
	s.applyProxy(r.Context())
	w.WriteHeader(http.StatusNoContent)
}

// handleHostDNS is a hint, not a gate: it shows what a routed hostname resolves to and,
// when this server has public addresses, whether one of them is among them. Behind NAT or
// a CDN the answer is "unknown" (null), and the hostname can still work.
func (s *Server) handleHostDNS(w http.ResponseWriter, r *http.Request) {
	host, routes, ok := s.routedHost(w, r)
	if !ok {
		return
	}
	// A wildcard record answers for any name under it: one is looked up in its place.
	lookup := host
	if proxy.IsWildcard(host) {
		lookup = "wildcard-check." + host[2:]
	}
	out := s.dnsHint(r.Context(), lookup, routes[0].TLSMode == store.TLSHTTPOnly)
	out["hostname"] = host
	writeJSON(w, http.StatusOK, out)
}

// dnsHint looks a hostname up and compares the answer with this server's public addresses.
// A hostname behind a CDN resolves to the CDN, so an address that is not this server's
// says nothing and stays "unknown": that is one whose addresses are all Cloudflare's
// (reported as cdn "cloudflare"), and one served over plain HTTP for a CDN that
// terminates TLS (behindCDN).
func (s *Server) dnsHint(ctx context.Context, hostname string, behindCDN bool) map[string]any {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	addrs, lookupErr := s.lookupHost(ctx, hostname)
	if addrs == nil {
		addrs = []string{}
	}
	server := s.serverAddrs()
	out := map[string]any{
		"hostname":         hostname,
		"resolves":         lookupErr == nil && len(addrs) > 0,
		"addresses":        addrs,
		"server_addresses": server,
		"points_here":      nil,
		"cdn":              cdnOf(addrs),
	}
	behindCDN = behindCDN || out["cdn"] != ""
	if len(server) > 0 {
		match := false
		for _, a := range addrs {
			for _, sa := range server {
				match = match || a == sa
			}
		}
		if match || !behindCDN {
			out["points_here"] = match
		}
	}
	return out
}

// ---- events ----

func (s *Server) handleListEvents(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 200 {
			invalid(w, "limit must be between 1 and 200")
			return
		}
		limit = n
	}
	list, err := s.store.ListEvents(r.Context(), limit)
	if err != nil {
		s.internal(w, "list events", err)
		return
	}
	writeJSON(w, http.StatusOK, mapSlice(list, func(e store.Event) eventJSON {
		return eventJSON{e.ID, e.Actor, e.Action, e.TargetType, e.TargetID, e.TargetName, e.Detail, e.CreatedAt}
	}))
}

// handleSearchEvents serves the Activity page: filters, a page and the total.
func (s *Server) handleSearchEvents(w http.ResponseWriter, r *http.Request) {
	v := r.URL.Query()
	q := store.EventQuery{Text: v.Get("q"), Actor: v.Get("actor"), Failures: v.Get("failures") == "1"}
	if g := v.Get("group"); g != "" {
		if _, ok := store.EventGroups[g]; !ok {
			invalid(w, "unknown group")
			return
		}
		q.Group = g
	}
	if q.Actor != "" && q.Actor != "people" && q.Actor != "system" {
		invalid(w, "actor must be people or system")
		return
	}
	if len(q.Text) > 200 {
		invalid(w, "the search is too long")
		return
	}
	switch v.Get("period") {
	case "", "all":
	case "24h":
		q.Since = time.Now().Add(-24 * time.Hour)
	case "7d":
		q.Since = time.Now().Add(-7 * 24 * time.Hour)
	case "30d":
		q.Since = time.Now().Add(-30 * 24 * time.Hour)
	default:
		invalid(w, "period must be 24h, 7d, 30d or all")
		return
	}
	page, size := 1, 25
	if p := v.Get("page"); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 100000 {
			invalid(w, "page must be a positive number")
			return
		}
		page = n
	}
	if p := v.Get("size"); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 10 || n > 100 {
			invalid(w, "size must be between 10 and 100")
			return
		}
		size = n
	}
	q.Limit, q.Offset = size, (page-1)*size
	list, total, err := s.store.SearchEvents(r.Context(), q)
	if err != nil {
		s.internal(w, "search events", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"page": page, "size": size, "total": total,
		"items": mapSlice(list, func(e store.Event) eventJSON {
			return eventJSON{e.ID, e.Actor, e.Action, e.TargetType, e.TargetID, e.TargetName, e.Detail, e.CreatedAt}
		})})
}

// validBuilder reports whether b is one of the builders of a Git app.
func validBuilder(b string) bool {
	switch b {
	case store.BuilderAuto, store.BuilderDockerfile, store.BuilderRailpack,
		store.BuilderNixpacks, store.BuilderBuildpacks, store.BuilderStatic:
		return true
	}
	return false
}
