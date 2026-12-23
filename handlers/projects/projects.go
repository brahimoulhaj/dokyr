package projects

import (
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"go.laravel.com/event"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/events"
	"app/handlers/passkeys"
	"app/internal/database"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/teams"
)

type ShowQuery struct {
	Tab string `json:"tab"`
}

const nameMessage = "name must be 1 to 64 characters"

type StoreInput struct {
	Name           string `json:"name"`
	Description    string `json:"description"`
	PrivateNetwork *bool  `json:"private_network"`
}

func (f *StoreInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required.Message(nameMessage), rule.Max(64).Message(nameMessage)),
		rule.Field(&f.Description, rule.Max(500).Message("description must be at most 500 characters")),
	)
}

type ProjectRow struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	AppCount    int       `json:"app_count"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	store.ProjectSummary
}

func Index(r *web.Request) *web.Response {
	st := services.Store(r)
	list, err := st.ListProjects(r)
	if err != nil {
		return web.Fail(err)
	}
	sums, err := st.ProjectSummaries(r)
	if err != nil {
		return web.Fail(err)
	}

	out := make([]ProjectRow, len(list))
	for i, p := range list {
		out[i] = ProjectRow{
			ID:             p.ID,
			Name:           p.Name,
			Description:    p.Description,
			AppCount:       p.AppCount,
			CreatedAt:      p.CreatedAt,
			UpdatedAt:      p.UpdatedAt,
			ProjectSummary: sums[p.ID],
		}
	}

	return inertia.Render("projects/Index", inertia.Props{
		"projects": out,
	})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StoreInput]()
	if err != nil {
		return web.Fail(err)
	}

	private := form.PrivateNetwork == nil || *form.PrivateNetwork
	if team := teams.FromContext(r); !private && (!models.CurrentUser(r).PlatformAdmin || team.Role != models.Owner && team.Role != models.Admin) {
		return web.Abortf(http.StatusForbidden, "Only a platform administrator can select shared networking")
	}

	st := services.Store(r)
	p, err := st.CreateProjectWithNetwork(r, form.Name, form.Description, private)
	if errors.Is(err, store.ErrConflict) {
		return web.Invalid("name", "a project with this name already exists")
	}
	if err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	if err := st.AddEvent(r, store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     "project.create",
		TargetType: "project",
		TargetID:   p.ID,
		TargetName: p.Name,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "project.create", "error", err)
	}

	if team := teams.FromContext(r); team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{
			OrgID:    team.ID,
			Resource: "projects",
			ID:       p.ID,
		})
	}

	return web.Redirect("/projects/" + p.ID)
}

type AppItem struct {
	VPC                 *string `json:"vpc"`
	GitRepository       string  `json:"git_repository"`
	GitBranch           string  `json:"git_branch"`
	Runtime             string  `json:"runtime_state"`
	ID                  string  `json:"id"`
	Name                string  `json:"name"`
	SourceType          string  `json:"source_type"`
	Image               string  `json:"image"`
	Port                int     `json:"port"`
	DesiredState        string  `json:"desired_state"`
	CurrentDeploymentID string  `json:"current_deployment_id"`
}

type DatabaseItem struct {
	VPC           *string  `json:"vpc"`
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Engine        string   `json:"engine"`
	Version       string   `json:"version"`
	Status        string   `json:"status"`
	DatabaseNames []string `json:"database_names"`
}

type RouteItem struct {
	URL         string `json:"url"`
	TLSMode     string `json:"tls_mode"`
	HostCount   int    `json:"host_count"`
	ID          string `json:"id"`
	Hostname    string `json:"hostname"`
	Path        string `json:"path"`
	AppID       string `json:"app_id"`
	AppName     string `json:"app_name"`
	StripPrefix bool   `json:"strip_prefix"`
}

func Show(r *web.Request) *web.Response {
	id := r.PathValue("id")
	st := services.Store(r)
	if err := st.InOrg(r, store.KindProject, id); errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if err != nil {
		return web.Fail(err)
	}
	p, err := st.GetProject(r, id)
	if errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	q, err := r.Query[ShowQuery]()
	if err != nil {
		return web.Fail(err)
	}
	tab := "apps"
	switch q.Tab {
	case "apps", "databases", "routing", "environment", "settings":
		tab = q.Tab
	}

	rawApps, err := st.ListApps(r, p.ID)
	if err != nil {
		return web.Fail(err)
	}
	apps := make([]AppItem, len(rawApps))
	appNames := map[string]string{}
	for i, a := range rawApps {
		apps[i] = AppItem{
			GitRepository: a.Git.Repository, GitBranch: a.Git.Branch,
			ID:                  a.ID,
			VPC:                 a.VPC,
			Name:                a.Name,
			SourceType:          a.SourceType,
			Image:               a.Image,
			Port:                a.Port,
			DesiredState:        a.DesiredState,
			CurrentDeploymentID: a.CurrentDeploymentID,
		}
		if runtime := services.From(r).Deployer; tab == "apps" && runtime != nil && a.CurrentDeploymentID != "" {
			apps[i].Runtime = runtime.RuntimeState(r, a.ID)
		}
		appNames[a.ID] = a.Name
	}

	rawDBs, err := st.ListProjectDBInstances(r, p.ID)
	if err != nil {
		return web.Fail(err)
	}
	dbs := make([]DatabaseItem, len(rawDBs))
	for i, d := range rawDBs {
		dbs[i] = DatabaseItem{
			ID:      d.ID,
			VPC:     d.VPC,
			Name:    d.Name,
			Engine:  d.Engine,
			Version: d.Version,
			Status:  d.Status,
		}
		if tab == "databases" {
			names, err := st.DBInstanceDatabaseNames(r, d.ID)
			if err != nil {
				return web.Fail(err)
			}
			dbs[i].DatabaseNames = names
			if svc := services.From(r).Databases; svc != nil && d.Status == "running" {
				dbs[i].Status = svc.Runtime(r, d.ID)
			}
		}
	}

	allRoutes, err := st.AllRoutes(r)
	if err != nil {
		return web.Fail(err)
	}
	hosts := map[string]int{}
	modes := map[string]string{}
	for _, rt := range allRoutes {
		hosts[rt.Hostname]++
		modes[rt.Hostname] = rt.TLSMode
	}
	var targets []inertia.Props
	if tab == "routing" {
		projects, err := st.ListProjects(r)
		if err != nil {
			return web.Fail(err)
		}
		for _, project := range projects {
			list := rawApps
			if project.ID != p.ID {
				list, err = st.ListApps(r, project.ID)
				if err != nil {
					return web.Fail(err)
				}
			}
			if len(list) == 0 {
				continue
			}
			options := make([]inertia.Props, len(list))
			for i, app := range list {
				options[i] = inertia.Props{"id": app.ID, "name": app.Name, "project_id": project.ID}
			}
			targets = append(targets, inertia.Props{"id": project.ID, "name": project.Name, "apps": options})
		}
	}
	routes := make([]RouteItem, 0)
	for _, rt := range allRoutes {
		if rt.ProjectID != p.ID {
			continue
		}
		routes = append(routes, RouteItem{
			URL:     services.From(r).RoutePorts.URL(rt),
			TLSMode: rt.TLSMode, HostCount: hosts[rt.Hostname],
			ID:          rt.ID,
			Hostname:    rt.Hostname,
			Path:        rt.Path,
			AppID:       rt.AppID,
			AppName:     appNames[rt.AppID],
			StripPrefix: rt.StripPrefix,
		})
	}

	var hasPasskey bool
	if tab == "apps" {
		hasPasskey, err = passkeys.HasPasskey(r)
		if err != nil {
			return web.Fail(err)
		}
	}
	var environment *inertia.Props
	if tab == "environment" {
		env, inherit, err := st.ProjectEnvironment(r, p.ID)
		if err != nil {
			return web.Fail(err)
		}
		order, err := st.ProjectEnvOrder(r, p.ID)
		if err != nil {
			return web.Fail(err)
		}
		environment = &inertia.Props{"values": env, "inherit": inherit, "order": order}
	}
	siblings, err := st.ListProjects(r)
	if err != nil {
		return web.Fail(err)
	}
	projects := make([]inertia.Props, len(siblings))
	for i, sibling := range siblings {
		projects[i] = inertia.Props{"id": sibling.ID, "name": sibling.Name, "app_count": sibling.AppCount}
	}
	return inertia.Render("projects/Show", inertia.Props{
		"tab":      tab,
		"projects": projects,
		"project": inertia.Props{
			"id":              p.ID,
			"name":            p.Name,
			"description":     p.Description,
			"app_count":       len(apps),
			"private_network": p.PrivateNetwork,
			"network_phase":   p.NetworkPhase,
			"created_at":      p.CreatedAt,
			"updated_at":      p.UpdatedAt,
		},
		"apps":      apps,
		"databases": dbs,
		"routes":    routes, "route_targets": targets, "host_modes": modes,
		"route_ports": services.From(r).RoutePorts,
		"environment": environment, "has_passkey": hasPasskey,
		"engines": database.Engines(),
	})
}

func Update(r *web.Request) *web.Response {
	id := r.PathValue("id")
	form, err := r.Validate[StoreInput]()
	if err != nil {
		return web.Fail(err)
	}

	st := services.Store(r)
	p, err := st.UpdateProject(r, id, form.Name, form.Description)
	if errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if errors.Is(err, store.ErrConflict) {
		return web.Invalid("name", "a project with this name already exists")
	}
	if err != nil {
		return web.Fail(err)
	}

	notifyProject(r, p.ID, p.Name, "project.update")
	return web.Redirect("/projects/"+p.ID+"?tab=settings").With("status", "project-updated")
}

func Destroy(r *web.Request) *web.Response {
	id := r.PathValue("id")
	st := services.Store(r)
	p, err := st.GetProject(r, id)
	if errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	err = st.DeleteProject(r, p.ID)
	if errors.Is(err, store.ErrConflict) {
		return web.Invalid("project", "delete the project's apps and database instances first")
	}
	if err != nil {
		return web.Fail(err)
	}

	if ex := services.From(r).Executor; ex != nil {
		if err := ex.RemoveProjectNetworks(r, p.ID); err != nil {
			slog.WarnContext(r, "clean up project network", "project", p.ID, "error", err)
		}
	}

	user := models.CurrentUser(r)
	if err := st.AddEvent(r, store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     "project.delete",
		TargetType: "project",
		TargetID:   p.ID,
		TargetName: p.Name,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "project.delete", "error", err)
	}

	if team := teams.FromContext(r); team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{
			OrgID:    team.ID,
			Resource: "projects",
			ID:       p.ID,
		})
	}

	return web.RedirectRoute("projects.index")
}

func notifyProject(r *web.Request, id, name, action string) {
	user := models.CurrentUser(r)
	if err := services.Store(r).AddEvent(r, store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     action,
		TargetType: "project",
		TargetID:   id,
		TargetName: name,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", action, "error", err)
	}

	if team := teams.FromContext(r); team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{
			OrgID:    team.ID,
			Resource: "projects",
			ID:       id,
		})
	}
}

var envName = regexp.MustCompile("^[a-zA-Z_][a-zA-Z0-9_]{0,255}$")

func UpdateEnvironment(r *web.Request) *web.Response {
	st := services.Store(r)
	id := r.PathValue("id")
	if err := st.InOrg(r, store.KindProject, id); errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if err != nil {
		return web.Fail(err)
	}
	p, err := st.GetProject(r, id)
	if err != nil {
		return web.Fail(err)
	}
	type input struct {
		Environment map[string]string `json:"environment"`
		Order       []string          `json:"environment_order"`
		Inherit     *bool             `json:"inherit"`
	}
	in, err := r.Bind[input]()
	if err != nil {
		return web.Fail(err)
	}
	if in.Environment == nil {
		in.Environment = map[string]string{}
	}
	inherit := in.Inherit != nil && *in.Inherit
	if len(in.Environment) > 500 {
		return web.Invalid("environment", "at most 500 environment variables are allowed")
	}
	total := 0
	for k, v := range in.Environment {
		if !envName.MatchString(k) || strings.ContainsRune(v, 0) {
			return web.Invalid("environment", "environment variable names must contain letters, digits or underscores and cannot start with a digit; values cannot contain NUL")
		}
		total += len(k) + len(v)
	}
	if total > 128*1024 {
		return web.Invalid("environment", "environment variables must total at most 128 KiB")
	}
	if err := store.ValidateEnvOrder(in.Order); err != nil {
		return web.Invalid("environment", err.Error())
	}
	if err := st.SaveProjectEnvironment(r, id, in.Environment, inherit, in.Order); err != nil {
		return web.Fail(err)
	}
	notifyProject(r, id, p.Name, "project.environment")
	return web.Redirect("/projects/" + id + "?tab=environment")
}
