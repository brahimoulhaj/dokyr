package apps

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"go.laravel.com/event"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/events"
	"app/internal/store"
	"app/internal/templates"
	"app/models"
	"app/services"
	"app/teams"
)

type StoreInput struct {
	Name        string  `json:"name"`
	SourceType  string  `json:"source_type"`
	Template    string  `json:"template"`
	Image       string  `json:"image"`
	RegistryID  string  `json:"registry_id"`
	GitRepo     string  `json:"git_repo"`
	GitBranch   string  `json:"git_branch"`
	GitSourceID string  `json:"git_source_id"`
	Port        int     `json:"port"`
	CPULimit    float64 `json:"cpu_limit"`
	MemoryMB    int64   `json:"memory_mb"`
}

func (f *StoreInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(64)),
		rule.Field(&f.Port, rule.Min(0), rule.Max(65535)),
	)
}

func Create(r *web.Request) *web.Response {
	projectID := r.PathValue("id")
	st := services.Store(r)
	proj, err := st.GetProject(r, projectID)
	if errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	rawRegs, err := st.ListRegistries(r)
	if err != nil {
		return web.Fail(err)
	}
	registries := make([]inertia.Props, len(rawRegs))
	for i, reg := range rawRegs {
		registries[i] = inertia.Props{"id": reg.ID, "name": reg.Name, "host": reg.Server}
	}

	rawGit, err := st.ListGitConnections(r)
	if err != nil {
		return web.Fail(err)
	}
	gitSources := make([]inertia.Props, len(rawGit))
	for i, g := range rawGit {
		gitSources[i] = inertia.Props{"id": g.ID, "name": g.Name, "provider": g.Type}
	}

	catalog := templates.All()
	tpls := make([]inertia.Props, len(catalog))
	for i, tpl := range catalog {
		tpls[i] = inertia.Props{
			"id":       tpl.ID,
			"name":     tpl.Name,
			"category": tpl.Category,
			"summary":  tpl.Description,
			"image":    tpl.Image,
			"port":     tpl.Port,
			"has_db":   tpl.Database != nil,
		}
	}

	return inertia.Render("apps/Create", inertia.Props{
		"project":     inertia.Props{"id": proj.ID, "name": proj.Name},
		"registries":  registries,
		"git_sources": gitSources,
		"templates":   tpls,
	})
}

func Store(r *web.Request) *web.Response {
	projectID := r.PathValue("id")
	st := services.Store(r)
	if _, err := st.GetProject(r, projectID); errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if err != nil {
		return web.Fail(err)
	}

	form, err := r.Validate[StoreInput]()
	if err != nil {
		return web.Fail(err)
	}

	var in store.AppInput
	switch form.SourceType {
	case "template":
		tpl, ok := templates.Get(form.Template)
		if !ok {
			return web.Invalid("template", "unknown template")
		}
		in, err = tpl.AppInput(form.Name)
		if err != nil {
			return web.Fail(err)
		}
	case "git":
		repo := strings.TrimSpace(form.GitRepo)
		if repo == "" {
			return web.Invalid("git_repo", "repository URL is required")
		}
		branch := strings.TrimSpace(form.GitBranch)
		if branch == "" {
			branch = "main"
		}
		in = store.AppInput{
			Name:       form.Name,
			SourceType: "git",
			Git: store.GitSource{
				Repository:   repo,
				Branch:       branch,
				ConnectionID: form.GitSourceID,
			},
			Port:     form.Port,
			CPULimit: form.CPULimit,
			MemoryMB: form.MemoryMB,
		}
	default:
		image := strings.TrimSpace(form.Image)
		if image == "" {
			return web.Invalid("image", "Docker image is required")
		}
		in = store.AppInput{
			Name:       form.Name,
			SourceType: "image",
			Image:      image,
			RegistryID: form.RegistryID,
			Port:       form.Port,
			CPULimit:   form.CPULimit,
			MemoryMB:   form.MemoryMB,
		}
	}

	app, err := st.CreateApp(r, projectID, in)
	if errors.Is(err, store.ErrConflict) {
		return web.Invalid("name", "an app with this name already exists in this project")
	}
	if err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	if err := st.AddEvent(r, store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     "app.create",
		TargetType: "app",
		TargetID:   app.ID,
		TargetName: app.Name,
		Detail:     app.Image,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "app.create", "error", err)
	}

	if team := teams.FromContext(r); team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{
			OrgID:    team.ID,
			Resource: "apps",
			ID:       app.ID,
		})
	}

	return web.Redirect("/projects/" + projectID + "/apps/" + app.ID)
}

type ShowQuery struct {
	Tab string `json:"tab"`
}

type UpdateInput struct {
	Name         string  `json:"name"`
	Image        string  `json:"image"`
	Port         int     `json:"port"`
	StartCommand string  `json:"start_command"`
	CPULimit     float64 `json:"cpu_limit"`
	MemoryMB     int64   `json:"memory_mb"`
}

func (f *UpdateInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(64)),
		rule.Field(&f.Port, rule.Min(0), rule.Max(65535)),
	)
}

func Show(r *web.Request) *web.Response {
	projectID := r.PathValue("id")
	appID := r.PathValue("app")
	st := services.Store(r)

	proj, err := st.GetProject(r, projectID)
	if errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	app, err := st.GetApp(r, appID)
	if errors.Is(err, store.ErrNotFound) || app.ProjectID != proj.ID {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	q, err := r.Query[ShowQuery]()
	if err != nil {
		return web.Fail(err)
	}
	tab := "deployments"
	switch q.Tab {
	case "deployments", "logs", "environment", "mounts", "processes", "health", "routing", "metrics", "terminal", "settings":
		tab = q.Tab
	}

	rawDeploys, err := st.ListDeployments(r, app.ID, 30)
	if err != nil {
		return web.Fail(err)
	}
	deploys := make([]inertia.Props, len(rawDeploys))
	for i, d := range rawDeploys {
		deploys[i] = inertia.Props{
			"id":          d.ID,
			"status":      d.Status,
			"trigger":     d.Trigger,
			"image":       d.Image,
			"commit_sha":  d.CommitSHA,
			"error":       d.Error,
			"created_at":  d.CreatedAt,
			"started_at":  d.StartedAt,
			"finished_at": d.FinishedAt,
		}
	}

	allRoutes, err := st.AllRoutes(r)
	if err != nil {
		return web.Fail(err)
	}
	routes := make([]inertia.Props, 0)
	for _, rt := range allRoutes {
		if rt.AppID != app.ID {
			continue
		}
		routes = append(routes, inertia.Props{
			"id":           rt.ID,
			"hostname":     rt.Hostname,
			"path":         rt.Path,
			"strip_prefix": rt.StripPrefix,
		})
	}

	hc, _, err := st.AppHealthCheck(r, app.ID)
	if err != nil {
		return web.Fail(err)
	}

	envEntries := make([]inertia.Props, 0, len(app.Environment))
	seenEnv := map[string]bool{}
	for _, k := range app.EnvOrder {
		if v, ok := app.Environment[k]; ok {
			envEntries = append(envEntries, inertia.Props{"key": k, "value": v})
			seenEnv[k] = true
		}
	}
	for k, v := range app.Environment {
		if !seenEnv[k] {
			envEntries = append(envEntries, inertia.Props{"key": k, "value": v})
		}
	}

	hookToken, _ := st.AppDeployHook(r, app.ID)

	runtimeState := ""
	needsRedeploy := false
	rollbackTargets := map[string]bool{}
	if svc := services.From(r); svc != nil && svc.Deployer != nil {
		runtimeState = svc.Deployer.RuntimeState(r, app.ID)
		needsRedeploy = svc.Deployer.NeedsRedeploy(r, app)
		if targets, terr := svc.Deployer.RollbackTargets(r, app, rawDeploys); terr == nil {
			rollbackTargets = targets
		}
	}

	return inertia.Render("apps/Show", inertia.Props{
		"tab":     tab,
		"project": inertia.Props{"id": proj.ID, "name": proj.Name},
		"app": inertia.Props{
			"id":                    app.ID,
			"name":                  app.Name,
			"source_type":           app.SourceType,
			"image":                 app.Image,
			"git_repository":        app.Git.Repository,
			"git_branch":            app.Git.Branch,
			"port":                  app.Port,
			"start_command":         app.StartCommand,
			"cpu_limit":             app.CPULimit,
			"memory_mb":             app.MemoryMB,
			"desired_state":         app.DesiredState,
			"runtime_state":         runtimeState,
			"needs_redeploy":        needsRedeploy,
			"current_deployment_id": app.CurrentDeploymentID,
			"deploy_hook_token":     hookToken,
			"mounts":                app.Mounts,
			"processes":             app.Processes,
			"environment":           envEntries,
			"updated_at":            app.UpdatedAt,
		},
		"deployments":      deploys,
		"rollback_targets": rollbackTargets,
		"routes":           routes,
		"health_check":     hc,
	})
}

func Update(r *web.Request) *web.Response {
	projectID := r.PathValue("id")
	appID := r.PathValue("app")
	st := services.Store(r)

	app, err := st.GetApp(r, appID)
	if errors.Is(err, store.ErrNotFound) || app.ProjectID != projectID {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	form, err := r.Validate[UpdateInput]()
	if err != nil {
		return web.Fail(err)
	}

	image := strings.TrimSpace(form.Image)
	if image == "" {
		image = app.Image
	}

	updated, err := st.UpdateApp(r, app.ID, store.AppInput{
		Name:         form.Name,
		SourceType:   app.SourceType,
		Image:        image,
		RegistryID:   app.RegistryID,
		Git:          app.Git,
		WatchPaths:   app.WatchPaths,
		StartCommand: form.StartCommand,
		Port:         form.Port,
		CPULimit:     form.CPULimit,
		MemoryMB:     form.MemoryMB,
		Mounts:       app.Mounts,
		Processes:    app.Processes,
		Ports:        app.Ports,
		Aliases:      app.Aliases,
		Environment:  app.Environment,
		EnvMeta:      app.EnvMeta,
		EnvOrder:     app.EnvOrder,
	})
	if errors.Is(err, store.ErrConflict) {
		return web.Invalid("name", "an app with this name already exists in this project")
	}
	if err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	if err := st.AddEvent(r, store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     "app.update",
		TargetType: "app",
		TargetID:   updated.ID,
		TargetName: updated.Name,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "app.update", "error", err)
	}

	if team := teams.FromContext(r); team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{
			OrgID:    team.ID,
			Resource: "apps",
			ID:       updated.ID,
		})
	}

	return web.Redirect("/projects/"+projectID+"/apps/"+updated.ID+"?tab=settings").With("status", "app-updated")
}

func Destroy(r *web.Request) *web.Response {
	projectID := r.PathValue("id")
	appID := r.PathValue("app")
	st := services.Store(r)

	app, err := st.GetApp(r, appID)
	if errors.Is(err, store.ErrNotFound) || app.ProjectID != projectID {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	if svc := services.From(r); svc != nil && svc.Deployer != nil {
		if err := svc.Deployer.Remove(r, app.ID); err != nil {
			slog.WarnContext(r, "remove app containers", "app_id", app.ID, "error", err)
		}
	}

	if err := st.DeleteApp(r, app.ID); err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	if err := st.AddEvent(r, store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     "app.delete",
		TargetType: "app",
		TargetID:   app.ID,
		TargetName: app.Name,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "app.delete", "error", err)
	}

	if team := teams.FromContext(r); team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{
			OrgID:    team.ID,
			Resource: "apps",
			ID:       app.ID,
		})
	}

	return web.Redirect("/projects/" + projectID)
}
