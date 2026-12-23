package apps

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/event"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/events"
	"app/internal/compose"
	"app/internal/database"
	"app/internal/deploy"
	"app/internal/store"
	"app/internal/templates"
	"app/models"
	"app/services"
	"app/teams"
)

type StoreInput struct {
	Name         string              `json:"name"`
	SourceType   string              `json:"source_type"`
	Template     string              `json:"template"`
	Image        string              `json:"image"`
	RegistryID   string              `json:"registry_id"`
	GitRepo      string              `json:"git_repo"`
	GitBranch    string              `json:"git_branch"`
	GitSourceID  string              `json:"git_source_id"`
	Builder      string              `json:"builder"`
	BuildContext string              `json:"build_context"`
	Dockerfile   string              `json:"dockerfile_path"`
	BuildOptions *store.BuildOptions `json:"build_options"`
	Environment  map[string]string   `json:"environment"`
	Address      string              `json:"address"`
	Port         int                 `json:"port"`
	CPULimit     float64             `json:"cpu_limit"`
	MemoryMB     int64               `json:"memory_mb"`
	VPC          *string             `json:"vpc"`
	Runtime      string              `json:"runtime"`
	Database     *templateDatabase   `json:"database"`
}

// templateDatabase asks for the database a template needs, on a worker or, by default,
// on this server.
type templateDatabase struct {
	WorkerID string `json:"worker_id"`
}

const vpcNameMessage = "Use a VPC name of up to 48 lowercase letters, digits or hyphens, starting with a letter"

const vpcMismatchMessage = "Choose the same VPC for the app and database"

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

	allProjects, err := st.ListProjects(r)
	if err != nil {
		return web.Fail(err)
	}
	projects := make([]inertia.Props, len(allProjects))
	for i, p := range allProjects {
		projects[i] = inertia.Props{"id": p.ID, "name": p.Name, "app_count": p.AppCount}
	}

	rawRegs, err := st.ListRegistries(r)
	if err != nil {
		return web.Fail(err)
	}
	registries := make([]inertia.Props, len(rawRegs))
	for i, reg := range rawRegs {
		registries[i] = inertia.Props{"id": reg.ID, "name": reg.Name, "server": reg.Server, "username": reg.Username}
	}

	builtin := ""
	if settings, err := st.GetRegistrySettings(r); err == nil && settings.Enabled {
		builtin = settings.Domain
	}

	rawGit, err := st.ListGitConnections(r)
	if err != nil {
		return web.Fail(err)
	}
	gitSources := make([]inertia.Props, len(rawGit))
	for i, g := range rawGit {
		gitSources[i] = inertia.Props{"id": g.ID, "name": g.Name, "type": g.Type}
	}

	return inertia.Render("apps/Create", inertia.Props{
		"project":          inertia.Props{"id": proj.ID, "name": proj.Name},
		"projects":         projects,
		"registries":       registries,
		"git_sources":      gitSources,
		"builtin_registry": builtin,
		"templates":        templateProps(),
	})
}

// templateProps is the catalog as the picker and its summary read it.
func templateProps() []inertia.Props {
	catalog := templates.All()
	out := make([]inertia.Props, len(catalog))
	for i, tpl := range catalog {
		var database inertia.Props
		if tpl.Database != nil {
			database = inertia.Props{"engine": tpl.Database.Engine}
		}
		volumes := make([]string, len(tpl.Volumes))
		for j, v := range tpl.Volumes {
			volumes[j] = v.Target
		}
		persistent := len(tpl.Volumes) > 0
		services := make([]inertia.Props, len(tpl.Services))
		for j, s := range tpl.Services {
			services[j] = inertia.Props{"name": s.Name, "image": s.Image}
			persistent = persistent || len(s.Volumes) > 0
		}
		out[i] = inertia.Props{
			"id":          tpl.ID,
			"persistent":  persistent,
			"name":        tpl.Name,
			"category":    tpl.Category,
			"description": tpl.Description,
			"image":       tpl.Image,
			"port":        tpl.Port,
			"database":    database,
			"volumes":     volumes,
			"variables":   slices.Sorted(maps.Keys(tpl.Env)),
			"services":    services,
		}
	}
	return out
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
	form.Name = strings.TrimSpace(form.Name)
	if !store.ValidVPC(form.VPC) {
		return web.Invalid("vpc", vpcNameMessage)
	}

	if form.SourceType == "template" {
		return storeTemplate(r, projectID, form)
	}
	if form.Name == "" {
		return web.Invalid("name", "app name is required")
	}

	in := store.AppInput{
		Name:        form.Name,
		SourceType:  form.SourceType,
		RegistryID:  form.RegistryID,
		Environment: form.Environment,
		Port:        form.Port,
		CPULimit:    form.CPULimit,
		MemoryMB:    form.MemoryMB,
		VPC:         form.VPC,
	}
	if in.Environment == nil {
		in.Environment = map[string]string{}
	}
	if in.SourceType == "" {
		in.SourceType = store.SourceImage
	}
	if in.SourceType == store.SourceGit {
		in.Git = store.GitSource{
			Repository:   strings.TrimSpace(form.GitRepo),
			Branch:       strings.TrimSpace(form.GitBranch),
			Builder:      form.Builder,
			ConnectionID: form.GitSourceID,
			BuildContext: strings.TrimSpace(form.BuildContext),
			Dockerfile:   strings.TrimSpace(form.Dockerfile),
		}
		if in.Git.Branch == "" {
			in.Git.Branch = "main"
		}
		if in.Git.Builder == "" {
			in.Git.Builder = store.BuilderAuto
		}
		if in.Git.Dockerfile == "" {
			in.Git.Dockerfile = "Dockerfile"
		}
		if form.BuildOptions != nil {
			in.Git.Options = *form.BuildOptions
		}
	} else {
		in.Image = strings.TrimSpace(form.Image)
	}
	in.EnvOrder = slices.Sorted(maps.Keys(in.Environment))
	if invalid := invalidApp(in); invalid != nil {
		return invalid
	}
	// The connection, registry and repository checks, once the fields are well formed.
	source := UpdateInput{SourceType: &in.SourceType}
	if invalid := updateSource(r, source, &in); invalid != nil {
		return invalid
	}
	if denied := authorizeAppChanges(r, store.AppInput{}, in); denied != nil {
		return denied
	}

	app, err := st.CreateApp(r, projectID, in)
	if errors.Is(err, store.ErrConflict) {
		return web.Invalid("name", "an app with this name already exists in the project")
	}
	if err != nil {
		return web.Fail(err)
	}
	if fail := placeApp(r, app, form.Runtime); fail != nil {
		if err := st.DeleteApp(context.WithoutCancel(r), app.ID); err != nil {
			slog.ErrorContext(r, "app cleanup", "app", app.ID, "error", err)
		}
		return fail
	}
	// New apps wait for their port to accept a connection; older ones keep the short wait.
	if err := st.SetAppHealthCheck(r, app.ID, store.DefaultHealthCheck()); err != nil {
		slog.ErrorContext(r, "default health check", "app", app.ID, "error", err)
	}
	recordCreated(r, app, "")

	destination := appURL(app)
	if address := strings.TrimSpace(form.Address); address != "" {
		// The app exists either way; a refused address is fixed on its Routing tab.
		if saveAppRoute(r, app, "", routeInput{Hostname: address}) != nil {
			destination += "?tab=routing"
		}
	}
	return web.Redirect(destination)
}

func placeApp(r *web.Request, app store.App, target string) *web.Response {
	if target == "" {
		return nil
	}
	if problem := services.Panel(r).Place(r.Request, teams.Actor(r), app, target); problem != "" {
		return web.Invalid("runtime", problem)
	}
	return nil
}

// storeTemplate creates a template's app with its volumes and variables, and the apps of
// its services. Nothing is deployed. A requested database is provisioned in the background;
// otherwise the variables it fills stay empty until the app's owner connects one.
func storeTemplate(r *web.Request, projectID string, form StoreInput) *web.Response {
	tpl, ok := templates.Get(form.Template)
	if !ok {
		return web.Invalid("template", "unknown template")
	}
	name := form.Name
	if name == "" {
		name = tpl.ID
	}
	stack, err := tpl.Stack(name)
	if err != nil {
		return web.Fail(err)
	}
	if form.VPC != nil && *form.VPC == "" && (form.Database != nil || len(stack) > 1) {
		return web.Invalid("vpc", vpcMismatchMessage)
	}
	var instance store.DBInstance
	if form.Database != nil {
		spec := tpl.Database
		if spec == nil {
			return web.Invalid("database", "this app's template uses no database")
		}
		if services.From(r).Databases == nil {
			return web.Abort(http.StatusServiceUnavailable)
		}
		if problem := services.Panel(r).DatabaseTargetProblem(r.Request, teams.Actor(r), form.Database.WorkerID); problem != "" {
			return web.Invalid("database", problem)
		}
		instance = store.DBInstance{VPC: form.VPC, ProjectID: projectID, Name: name + "-db", Engine: spec.Engine, Version: spec.Version, DatabaseName: spec.Name, Username: spec.Name, MemoryMB: 512, CPULimit: 1, WorkerID: form.Database.WorkerID}
		if err := database.Validate(instance); err != nil {
			return web.Invalid("database", err.Error())
		}
		values, _ := tpl.Connect(instance.Name, nil)
		maps.Copy(stack[0].Environment, values)
	}
	for _, app := range stack {
		if _, message := appProblem(app.AppInput); message != "" {
			return web.Invalid("name", app.Name+": "+message)
		}
		if denied := authorizeAppChanges(r, store.AppInput{}, app.AppInput); denied != nil {
			return denied
		}
	}

	st := services.Store(r)
	var created []store.App
	// All the apps or none: a product with a part missing would not work.
	undo := func() {
		for _, c := range created {
			if err := st.DeleteApp(r, c.ID); err != nil {
				slog.ErrorContext(r, "template cleanup", "app", c.ID, "error", err)
			}
		}
	}
	hosts := map[string]string{}
	for _, app := range stack {
		app.VPC = form.VPC
		a, err := st.CreateApp(r, projectID, app.AppInput)
		if errors.Is(err, store.ErrConflict) {
			undo()
			return web.Invalid("name", "an app named "+app.Name+" already exists in the project")
		}
		if err != nil {
			undo()
			return web.Fail(err)
		}
		created = append(created, a)
		if fail := placeApp(r, a, form.Runtime); fail != nil {
			undo()
			return fail
		}
		hosts[a.Name] = deploy.AppHost(a.ID)
		hc := store.DefaultHealthCheck()
		if app.NoProbe {
			hc = store.LegacyHealthCheck()
		} else if app.StartPeriod > 0 {
			hc.StartPeriod = app.StartPeriod
		}
		if err := st.SetAppHealthCheck(r, a.ID, hc); err != nil {
			slog.ErrorContext(r, "default health check", "app", a.ID, "error", err)
		}
	}
	// A file names the other apps by their hostnames, known now that they exist.
	for i, app := range stack {
		mounts, changed := templates.Hosts(app.Mounts, hosts)
		if !changed {
			continue
		}
		app.Mounts = mounts
		a, err := st.UpdateApp(r, created[i].ID, app.AppInput)
		if err != nil {
			undo()
			return web.Fail(err)
		}
		created[i] = a
	}
	if form.Database != nil {
		d, _, err := services.From(r).Databases.CreateWithOperation(r, instance)
		if err != nil {
			undo()
			if errors.Is(err, database.ErrInvalid) || errors.Is(err, database.ErrBusy) {
				return web.Invalid("database", err.Error())
			}
			if errors.Is(err, store.ErrConflict) {
				return web.Invalid("database", "a database instance with this name already exists in the project")
			}
			return web.Fail(err)
		}
		recordDatabase(r, d)
	}
	for _, a := range created {
		recordCreated(r, a, "template "+tpl.ID)
	}
	return web.Redirect(appURL(created[0]))
}

type composeApp struct {
	ID           string   `json:"id,omitempty"`
	Name         string   `json:"name"`
	Image        string   `json:"image"`
	Port         int      `json:"port"`
	Variables    []string `json:"variables"`
	Volumes      []string `json:"volumes"`
	StartCommand string   `json:"start_command"`
}

type composeResult struct {
	Apps  []composeApp   `json:"apps"`
	Notes []compose.Note `json:"notes"`
}

type composeInput struct {
	VPC     *string `json:"vpc"`
	Compose string  `json:"compose"`
	DryRun  bool    `json:"dry_run"`
}

// ImportCompose converts a pasted Compose file into one app per service. With dry_run
// nothing is created: the answer is what would be. The apps are not deployed.
func ImportCompose(r *web.Request) *web.Response {
	st := services.Store(r)
	proj, err := st.GetProject(r, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if err != nil {
		return web.Fail(err)
	}
	in, err := r.Bind[composeInput]()
	if err != nil {
		return web.Fail(err)
	}
	refuse := func(message string) *web.Response {
		return web.JSON(map[string]string{"message": message}).WithStatus(http.StatusUnprocessableEntity)
	}
	if !store.ValidVPC(in.VPC) {
		return refuse(vpcNameMessage)
	}
	if len(in.Compose) > 256*1024 {
		return refuse("the Compose file must be at most 256 KiB")
	}
	result, err := compose.Convert([]byte(in.Compose))
	if err != nil {
		return refuse(err.Error())
	}
	existing, err := st.ListApps(r, proj.ID)
	if err != nil {
		return web.Fail(err)
	}
	taken := map[string]bool{}
	for _, a := range existing {
		taken[a.Name] = true
	}

	out := composeResult{Apps: []composeApp{}, Notes: append([]compose.Note{}, result.Notes...)}
	for _, app := range result.Apps {
		if _, message := appProblem(app); message != "" {
			return refuse("service " + app.Name + ": " + message)
		}
		if denied := authorizeAppChanges(r, store.AppInput{}, app); denied != nil {
			return denied
		}
		if taken[app.Name] {
			return refuse("an app named " + app.Name + " already exists in the project: rename the service")
		}
		item := composeApp{Name: app.Name, Image: app.Image, Port: app.Port, StartCommand: app.StartCommand, Variables: []string{}, Volumes: []string{}}
		item.Variables = append(item.Variables, slices.Sorted(maps.Keys(app.Environment))...)
		for _, m := range app.Mounts {
			item.Volumes = append(item.Volumes, m.Target)
		}
		if result.NoPort[app.Name] {
			item.Port = 0
		}
		out.Apps = append(out.Apps, item)
	}
	if in.DryRun {
		return web.JSON(out)
	}

	var created []store.App
	for i, app := range result.Apps {
		app.VPC = in.VPC
		a, err := st.CreateApp(r, proj.ID, app)
		if err != nil {
			// All the services or none: a stack with a part missing would not work.
			for _, c := range created {
				if derr := st.DeleteApp(r, c.ID); derr != nil {
					slog.ErrorContext(r, "compose cleanup", "app", c.ID, "error", derr)
				}
			}
			if errors.Is(err, store.ErrConflict) {
				return refuse("an app named " + app.Name + " already exists in the project")
			}
			return web.Fail(err)
		}
		// A service without a port has none to probe: it is healthy when its container stays up.
		hc := store.DefaultHealthCheck()
		if result.NoPort[app.Name] {
			hc = store.LegacyHealthCheck()
		}
		if err := st.SetAppHealthCheck(r, a.ID, hc); err != nil {
			slog.ErrorContext(r, "default health check", "app", a.ID, "error", err)
		}
		created = append(created, a)
		out.Apps[i].ID = a.ID
	}
	for _, a := range created {
		recordCreated(r, a, "compose "+a.Image)
	}
	return web.JSON(out).WithStatus(http.StatusCreated)
}

func recordDatabase(r *web.Request, d store.DBInstance) {
	user := models.CurrentUser(r)
	if err := services.Store(r).AddEvent(r, store.Event{
		UserID: user.ID, Actor: user.Email, Action: "database.create",
		TargetType: "database", TargetID: d.ID, TargetName: d.Name, Detail: d.Engine + " " + d.Version,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "database.create", "error", err)
	}
}

func recordCreated(r *web.Request, app store.App, detail string) {
	if detail == "" {
		detail = app.Image
	}
	user := models.CurrentUser(r)
	if err := services.Store(r).AddEvent(r, store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     "app.create",
		TargetType: "app",
		TargetID:   app.ID,
		TargetName: app.Name,
		Detail:     detail,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "app.create", "error", err)
	}
	if team := teams.FromContext(r); team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{OrgID: team.ID, Resource: "apps", ID: app.ID})
	}
}
