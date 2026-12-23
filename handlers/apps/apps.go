package apps

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/event"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/events"
	"app/handlers/passkeys"
	"app/internal/auth"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/teams"
)

const deploymentsPerPage = 10

type ShowQuery struct {
	Tab     string `json:"tab"`
	Section string `json:"section"`
	Page    int    `json:"page"`
}

type UpdateInput struct {
	WatchPaths   *[]string                     `json:"watch_paths"`
	Name         *string                       `json:"name"`
	Image        *string                       `json:"image"`
	Port         *int                          `json:"port"`
	StartCommand validation.Sometimes[*string] `json:"start_command"`
	CPULimit     *float64                      `json:"cpu_limit"`
	MemoryMB     *int64                        `json:"memory_mb"`
	SourceType   *string                       `json:"source_type"`
	RegistryID   validation.Sometimes[*string] `json:"registry_id"`
	GitRepo      *string                       `json:"git_repo"`
	GitBranch    *string                       `json:"git_branch"`
	GitSourceID  validation.Sometimes[*string] `json:"git_source_id"`
	Builder      *string                       `json:"builder"`
	BuildContext validation.Sometimes[*string] `json:"build_context"`
	Dockerfile   validation.Sometimes[*string] `json:"dockerfile_path"`
	BuildOptions *store.BuildOptions           `json:"build_options"`
}

func (f *UpdateInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Max(64)),
		rule.Field(&f.Port, rule.Min(0), rule.Max(65535)),
		rule.Field(&f.CPULimit, rule.Min(0), rule.Max(256)),
		rule.Field(&f.MemoryMB, rule.Min(0)),
	)
}

func Show(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	st := services.Store(r)
	project, err := st.GetProject(r, app.ProjectID)
	if err != nil {
		return web.Fail(err)
	}
	q, err := r.Query[ShowQuery]()
	if err != nil {
		return web.Fail(err)
	}
	tab := "overview"
	switch q.Tab {
	case "overview", "deployments", "routing", "logs", "metrics", "terminal", "settings":
		tab = q.Tab
	}
	page := 1
	if tab == "deployments" {
		page = max(1, min(q.Page, 1_000_000))
	}
	rawDeploys, total, err := st.ListDeploymentsPage(r, app.ID, deploymentsPerPage, (page-1)*deploymentsPerPage)
	if err != nil {
		return web.Fail(err)
	}
	pages := max(1, (total+deploymentsPerPage-1)/deploymentsPerPage)
	if page > pages {
		return web.Redirect(appURL(app) + "?tab=deployments")
	}

	var current any
	if app.CurrentDeploymentID != "" {
		d, err := st.GetDeployment(r, app.CurrentDeploymentID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return web.Fail(err)
		}
		if err == nil && d.AppID == app.ID {
			current = deploymentProps(d)
		}
	}
	var latest any
	if page > 1 {
		first, err := st.ListDeployments(r, app.ID, 1)
		if err != nil {
			return web.Fail(err)
		}
		if len(first) != 0 {
			latest = deploymentProps(first[0])
		}
	} else if len(rawDeploys) != 0 {
		latest = deploymentProps(rawDeploys[0])
	}

	rawRoutes, err := st.AppRoutes(r, app.ID)
	if err != nil {
		return web.Fail(err)
	}
	routes := make([]inertia.Props, 0, len(rawRoutes))
	for _, rt := range rawRoutes {
		routes = append(routes, inertia.Props{
			"id": rt.ID, "hostname": rt.Hostname, "path": rt.Path, "strip_prefix": rt.StripPrefix,
			"tls_mode": rt.TLSMode, "url": services.From(r).RoutePorts.URL(rt),
		})
	}

	details := inertia.Props{
		"id": app.ID, "name": app.Name, "source_type": app.SourceType, "image": app.Image, "registry_id": app.RegistryID,
		"git_repository": app.Git.Repository, "git_branch": app.Git.Branch, "git_source_id": app.Git.ConnectionID,
		"builder": app.Git.Builder, "build_context": app.Git.BuildContext, "dockerfile_path": app.Git.Dockerfile,
		"build_options": app.Git.Options, "port": app.Port, "start_command": app.StartCommand,
		"cpu_limit": app.CPULimit, "memory_mb": app.MemoryMB, "desired_state": app.DesiredState,
		"current_deployment_id": app.CurrentDeploymentID, "processes": app.Processes,
		"vpc": app.VPC, "pending_vpc": app.PendingVPC,
		"strategy": app.Strategy(), "runtime_state": "", "needs_redeploy": false, "push_deploy": app.PushDeploy, "watch_paths": app.WatchPaths,
	}
	props := inertia.Props{
		"tab": tab, "section": q.Section, "project": inertia.Props{"id": project.ID, "name": project.Name},
		"app": details, "routes": routes, "current_deployment": current, "latest_deployment": latest,
		"deployment_page": page, "deployment_pages": pages,
	}
	projectOptions, appOptions, err := appChoices(r, st, app.ProjectID)
	if err != nil {
		return web.Fail(err)
	}
	props["project_options"] = projectOptions
	props["app_options"] = appOptions
	database, err := databasePrompt(r, st, app)
	if err != nil {
		return web.Fail(err)
	}
	if database != nil {
		props["database_prompt"] = database
	}

	if tab == "settings" {
		if err := appSettingsProps(r, st, app, q.Section, props); err != nil {
			return web.Fail(err)
		}
	}

	var rollbackTargets map[string]bool
	if runtime := services.From(r).Deployer; runtime != nil {
		details["runtime_state"] = runtime.RuntimeState(r, app.ID)
		details["needs_redeploy"] = runtime.NeedsRedeploy(r, app)
		if tab == "overview" {
			if health, ok := runtime.AppHealth(app.ID); ok {
				details["health"] = health
			}
			details["process_states"] = runtime.ProcessStates(r, app)
		}
		if tab == "deployments" {
			rollbackTargets, _ = runtime.RollbackTargets(r, app, rawDeploys)
		}
	}
	deploys := make([]inertia.Props, len(rawDeploys))
	for i, d := range rawDeploys {
		deploys[i] = deploymentProps(d)
		deploys[i]["can_roll_back"] = rollbackTargets[d.ID]
	}
	props["deployments"] = deploys
	return inertia.Render("apps/Show", props)
}

func deploymentProps(d store.Deployment) inertia.Props {
	var started, finished *time.Time
	if !d.StartedAt.IsZero() {
		started = &d.StartedAt
	}
	if !d.FinishedAt.IsZero() {
		finished = &d.FinishedAt
	}
	return inertia.Props{
		"id": d.ID, "status": d.Status, "image": d.Image, "commit_sha": d.CommitSHA,
		"commit_message": d.CommitMessage, "port": d.Port, "error": d.Error,
		"created_at": d.CreatedAt, "started_at": started, "finished_at": finished,
		"rollback_of": d.RollbackOf, "phase": d.Phase, "phases": d.Phases,
	}
}

func appChoices(r *web.Request, st *store.Store, projectID string) ([]inertia.Props, []inertia.Props, error) {
	projects, err := st.ListProjects(r)
	if err != nil {
		return nil, nil, err
	}
	apps, err := st.ListApps(r, projectID)
	if err != nil {
		return nil, nil, err
	}
	projectOptions := make([]inertia.Props, 0, len(projects))
	for _, p := range projects {
		projectOptions = append(projectOptions, inertia.Props{"value": p.ID, "label": p.Name})
	}
	appOptions := make([]inertia.Props, 0, len(apps))
	for _, a := range apps {
		appOptions = append(appOptions, inertia.Props{"value": a.ID, "label": a.Name})
	}
	return projectOptions, appOptions, nil
}

func appSettingsProps(r *web.Request, st *store.Store, app store.App, section string, props inertia.Props) error {
	switch section {
	case "environment":
		props["environment"] = store.VisibleEnvironment(app.Environment, app.EnvMeta)
		props["environment_meta"] = app.EnvMeta
		props["environment_order"] = app.EnvOrder
		mail, err := appMailProps(r, st, app)
		if err != nil {
			return err
		}
		props["app_mail"] = mail
	case "volumes":
		props["mounts"] = app.Mounts
		return volumeBackupProps(r, st, app, props)
	case "health":
		health, saved, err := st.AppHealthCheck(r, app.ID)
		if err != nil {
			return err
		}
		props["health_check"] = struct {
			store.HealthCheck
			Saved bool `json:"saved"`
		}{health, saved}
	case "source":
		registries, err := st.ListRegistries(r)
		if err != nil {
			return err
		}
		registryOptions := make([]inertia.Props, 0, len(registries))
		for _, registry := range registries {
			registryOptions = append(registryOptions, inertia.Props{"value": registry.ID, "label": registry.Name, "note": registry.Server})
		}
		git, err := st.ListGitConnections(r)
		if err != nil {
			return err
		}
		gitOptions := make([]inertia.Props, 0, len(git))
		for _, connection := range git {
			gitOptions = append(gitOptions, inertia.Props{"value": connection.ID, "label": connection.Name, "provider": connection.Type})
		}
		props["registry_options"] = registryOptions
		props["git_options"] = gitOptions
	case "webhook":
		token, err := st.AppDeployHook(r, app.ID)
		if err != nil {
			return err
		}
		props["deploy_hook_token"] = token
	}
	if section == "source" || section == "webhook" {
		available, err := pushDeployAvailable(r, st, app)
		if err != nil {
			return err
		}
		props["push_deploy_available"] = available
	}
	return nil
}

func appURL(app store.App) string {
	return "/projects/" + app.ProjectID + "/apps/" + app.ID
}

func Update(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	st := services.Store(r)
	form, err := r.Validate[UpdateInput]()
	if err != nil {
		return web.Fail(err)
	}
	input := appInputFrom(app)
	if form.Name != nil {
		input.Name = strings.TrimSpace(*form.Name)
	}
	if form.Port != nil {
		input.Port = *form.Port
	}
	setOptionalString(&input.StartCommand, form.StartCommand)
	if form.CPULimit != nil {
		input.CPULimit = *form.CPULimit
	}
	if form.MemoryMB != nil {
		input.MemoryMB = *form.MemoryMB
	}
	if form.WatchPaths != nil {
		input.WatchPaths = *form.WatchPaths
	}
	applySource(form, &input)
	withGitDefaults(&input)
	if invalid := invalidApp(input); invalid != nil {
		return invalid
	}
	// The connection, registry and repository checks, once the fields are well formed.
	if invalid := updateSource(r, form, &input); invalid != nil {
		return invalid
	}
	if denied := authorizeAppChanges(r, appInputFrom(app), input); denied != nil {
		return denied
	}

	updated, err := st.UpdateApp(r, app.ID, input)
	if errors.Is(err, store.ErrConflict) {
		return web.Invalid("name", "an app with this name already exists in the project")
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

	return settingsRedirect(r, updated).With("status", "app-updated")
}

func Destroy(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	if err := removeApp(r, app); err != nil {
		return web.Fail(err)
	}
	return web.Redirect("/projects/" + app.ProjectID)
}

func DestroySelected(r *web.Request) *web.Response {
	type selection struct {
		IDs      []string `json:"ids"`
		Password string   `json:"password"`
	}
	in, err := r.Bind[selection]()
	if err != nil {
		return web.Fail(err)
	}
	if len(in.IDs) == 0 {
		return web.Invalid("ids", "Choose at least one app.")
	}
	if in.Password != "" {
		ok, err := auth.VerifyPassword(models.CurrentUser(r).PasswordHash, in.Password)
		if err != nil || !ok {
			return web.Invalid("password", "Incorrect password.")
		}
	} else if !passkeys.TakeConfirmation(r) {
		return web.Invalid("password", "Confirm with your password or passkey.")
	}
	st := services.Store(r)
	id := r.PathValue("id")
	if err := st.InOrg(r, store.KindProject, id); errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if err != nil {
		return web.Fail(err)
	}
	apps, err := st.ListApps(r, id)
	if err != nil {
		return web.Fail(err)
	}
	byID := make(map[string]store.App, len(apps))
	for _, app := range apps {
		byID[app.ID] = app
	}
	selected := make([]store.App, 0, len(in.IDs))
	for _, appID := range in.IDs {
		app, ok := byID[appID]
		if !ok {
			return web.Abort(http.StatusNotFound)
		}
		selected = append(selected, app)
		delete(byID, appID)
	}
	failed := []string{}
	for _, app := range selected {
		if err := removeApp(r, app); err != nil {
			failed = append(failed, app.ID)
		}
	}
	return web.JSON(map[string]any{"failed": failed})
}

func removeApp(r *web.Request, app store.App) error {
	st := services.Store(r)

	if svc := services.From(r); svc != nil && svc.Deployer != nil {
		_, err := st.QueuePanelJob(r, store.PanelJob{UserID: models.CurrentUser(r).ID, Kind: "app.delete", Resource: app.ID, Label: "Delete " + app.Name, Href: "/projects/" + app.ProjectID})
		return err
	}

	if err := st.DeleteApp(r, app.ID); err != nil {
		return err
	}

	notifyApp(r, "app.delete", app, "")
	return nil
}
