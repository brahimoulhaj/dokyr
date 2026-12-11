package apps

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/event"
	"go.laravel.com/web"

	"app/events"
	panelauth "app/internal/auth"
	"app/internal/executor"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/teams"
)

func loadApp(r *web.Request) (store.App, *web.Response) {
	projectID := r.PathValue("id")
	appID := r.PathValue("app")
	app, err := services.Store(r).GetApp(r, appID)
	if errors.Is(err, store.ErrNotFound) || app.ProjectID != projectID {
		return store.App{}, web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return store.App{}, web.Fail(err)
	}
	return app, nil
}

func appInputFrom(app store.App) store.AppInput {
	return store.AppInput{
		Name:         app.Name,
		SourceType:   app.SourceType,
		Image:        app.Image,
		RegistryID:   app.RegistryID,
		Git:          app.Git,
		WatchPaths:   app.WatchPaths,
		StartCommand: app.StartCommand,
		Port:         app.Port,
		CPULimit:     app.CPULimit,
		MemoryMB:     app.MemoryMB,
		Mounts:       app.Mounts,
		Processes:    app.Processes,
		Ports:        app.Ports,
		Aliases:      app.Aliases,
		Environment:  app.Environment,
		EnvMeta:      app.EnvMeta,
		EnvOrder:     app.EnvOrder,
	}
}

func notifyApp(r *web.Request, action string, app store.App, detail string) {
	user := models.CurrentUser(r)
	if user != nil {
		if err := services.Store(r).AddEvent(r, store.Event{
			UserID:     user.ID,
			Actor:      user.Email,
			Action:     action,
			TargetType: "app",
			TargetID:   app.ID,
			TargetName: app.Name,
			Detail:     detail,
		}); err != nil {
			slog.ErrorContext(r, "record event", "action", action, "error", err)
		}
	}
	if team := teams.FromContext(r); team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{
			OrgID:    team.ID,
			Resource: "apps",
			ID:       app.ID,
		})
	}
}

func Deploy(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}

	svc := services.From(r)
	if svc != nil && svc.Deployer != nil {
		dep, _, err := svc.Deployer.DeployOrQueue(r, app.ID, "manual")
		if err != nil {
			return web.Redirect("/projects/"+app.ProjectID+"/apps/"+app.ID+"?tab=deployments").With("status", "deploy-error: "+err.Error())
		}
		notifyApp(r, "app.deploy", app, dep.ID)
		return web.Redirect("/projects/" + app.ProjectID + "/apps/" + app.ID + "?tab=deployments")
	}

	// Fallback when runtime deployer is disabled (e.g., APP_ENV=testing).
	dep, err := services.Store(r).CreateDeployment(r, app.ID, "manual", app.Image, app.Port, func(id string) string {
		return "/tmp/dokyr-deploy-" + id + ".log"
	})
	if err != nil {
		return web.Fail(err)
	}
	notifyApp(r, "app.deploy", app, dep.ID)
	return web.Redirect("/projects/" + app.ProjectID + "/apps/" + app.ID + "?tab=deployments")
}

func Stop(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	if svc := services.From(r); svc != nil && svc.Deployer != nil {
		if err := svc.Deployer.Stop(r, app.ID); err != nil {
			return web.Fail(err)
		}
	} else {
		if err := services.Store(r).SetAppDesiredState(r, app.ID, store.StateStopped); err != nil {
			return web.Fail(err)
		}
	}
	notifyApp(r, "app.stop", app, "")
	return web.Redirect("/projects/" + app.ProjectID + "/apps/" + app.ID)
}

func Start(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	if svc := services.From(r); svc != nil && svc.Deployer != nil {
		if err := svc.Deployer.Start(r, app.ID); err != nil {
			return web.Fail(err)
		}
	} else {
		if err := services.Store(r).SetAppDesiredState(r, app.ID, store.StateRunning); err != nil {
			return web.Fail(err)
		}
	}
	notifyApp(r, "app.start", app, "")
	return web.Redirect("/projects/" + app.ProjectID + "/apps/" + app.ID)
}

func Restart(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	if svc := services.From(r); svc != nil && svc.Deployer != nil {
		if err := svc.Deployer.Restart(r, app.ID); err != nil {
			return web.Fail(err)
		}
	}
	notifyApp(r, "app.restart", app, "")
	return web.Redirect("/projects/" + app.ProjectID + "/apps/" + app.ID)
}

func Rollback(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	depID := r.PathValue("dep")
	if svc := services.From(r); svc != nil && svc.Deployer != nil {
		if _, err := svc.Deployer.Rollback(r, depID); err != nil {
			return web.Fail(err)
		}
	}
	notifyApp(r, "app.rollback", app, depID)
	return web.Redirect("/projects/" + app.ProjectID + "/apps/" + app.ID + "?tab=deployments")
}

func CancelDeployment(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	depID := r.PathValue("dep")
	if svc := services.From(r); svc != nil && svc.Deployer != nil {
		_ = svc.Deployer.Cancel(depID)
	}
	notifyApp(r, "deployment.cancel", app, depID)
	return web.Redirect("/projects/" + app.ProjectID + "/apps/" + app.ID + "?tab=deployments")
}

func StreamLogs(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	process := r.URL.Query().Get("process")
	svc := services.From(r)
	if svc == nil || svc.Deployer == nil {
		return (web.EventStream{
			WithoutEndEvent: true,
			Stream: func(send func(web.Event) error) error {
				return send(web.Event{Name: "log", Data: "Runtime executor unavailable in this environment."})
			},
		}).Response()
	}

	return (web.EventStream{
		KeepAlive:       15 * time.Second,
		WithoutEndEvent: true,
		Stream: func(send func(web.Event) error) error {
			return svc.Deployer.StreamLogs(r.Context(), app.ID, process, executor.LogOptions{
				Tail:   200,
				Follow: true,
			}, func(line executor.LogLine) {
				_ = send(web.Event{Name: "log", Data: line.Text})
			})
		},
	}).Response()
}

type envInput struct {
	Raw string `json:"raw"`
}

func UpdateEnvironment(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	in, err := r.Bind[envInput]()
	if err != nil {
		return web.Fail(err)
	}

	env := map[string]string{}
	order := []string{}
	for _, rawLine := range strings.Split(in.Raw, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		k = strings.TrimSpace(k)
		if !ok || k == "" {
			continue
		}
		if _, exists := env[k]; !exists {
			order = append(order, k)
		}
		env[k] = v
	}

	upd := appInputFrom(app)
	upd.Environment = env
	upd.EnvOrder = order
	if _, err := services.Store(r).UpdateApp(r, app.ID, upd); err != nil {
		return web.Fail(err)
	}
	notifyApp(r, "app.env.update", app, "")
	return web.Redirect("/projects/"+app.ProjectID+"/apps/"+app.ID+"?tab=environment").With("status", "env-updated")
}

type mountsInput struct {
	Mounts []store.AppMount `json:"mounts"`
}

func UpdateMounts(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	in, err := r.Bind[mountsInput]()
	if err != nil {
		return web.Fail(err)
	}

	// Only owners/admins may add or modify bind mounts to host paths.
	team := teams.FromContext(r)
	isAdmin := team != nil && (team.Role == models.Owner || team.Role == models.Admin)
	for _, m := range in.Mounts {
		if m.Type == "bind" && !isAdmin {
			return web.Abortf(http.StatusForbidden, "Only admins can configure host bind mounts.")
		}
	}

	upd := appInputFrom(app)
	upd.Mounts = in.Mounts
	if _, err := services.Store(r).UpdateApp(r, app.ID, upd); err != nil {
		return web.Fail(err)
	}
	notifyApp(r, "app.mounts.update", app, "")
	return web.Redirect("/projects/"+app.ProjectID+"/apps/"+app.ID+"?tab=mounts").With("status", "mounts-updated")
}

type processesInput struct {
	Processes []store.AppProcess `json:"processes"`
}

func UpdateProcesses(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	in, err := r.Bind[processesInput]()
	if err != nil {
		return web.Fail(err)
	}

	clean := make([]store.AppProcess, 0, len(in.Processes))
	for _, p := range in.Processes {
		name := strings.TrimSpace(p.Name)
		cmd := strings.TrimSpace(p.Command)
		if name == "" || cmd == "" {
			continue
		}
		clean = append(clean, store.AppProcess{Name: name, Command: cmd})
	}

	upd := appInputFrom(app)
	upd.Processes = clean
	if _, err := services.Store(r).UpdateApp(r, app.ID, upd); err != nil {
		return web.Fail(err)
	}
	notifyApp(r, "app.processes.update", app, "")
	return web.Redirect("/projects/"+app.ProjectID+"/apps/"+app.ID+"?tab=processes").With("status", "processes-updated")
}

func UpdateHealthCheck(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	hc, err := r.Bind[store.HealthCheck]()
	if err != nil {
		return web.Fail(err)
	}
	switch hc.Type {
	case store.HealthTCP, store.HealthHTTP, store.HealthRunning:
	default:
		return web.Invalid("type", "health check type must be tcp, http, or running")
	}
	if hc.Path == "" {
		hc.Path = "/"
	}
	if hc.Interval <= 0 {
		hc.Interval = 2
	}
	if hc.Timeout <= 0 {
		hc.Timeout = 5
	}
	if hc.Retries <= 0 {
		hc.Retries = 3
	}
	if hc.StartPeriod < 0 {
		hc.StartPeriod = 0
	}
	if hc.Drain < 0 {
		hc.Drain = 0
	}

	if err := services.Store(r).SetAppHealthCheck(r, app.ID, hc); err != nil {
		return web.Fail(err)
	}
	notifyApp(r, "app.health.update", app, hc.Type)
	return web.Redirect("/projects/"+app.ProjectID+"/apps/"+app.ID+"?tab=health").With("status", "health-updated")
}

type routeInput struct {
	Hostname    string `json:"hostname"`
	Path        string `json:"path"`
	StripPrefix bool   `json:"strip_prefix"`
}

func AddRoute(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	in, err := r.Bind[routeInput]()
	if err != nil {
		return web.Fail(err)
	}
	host := strings.ToLower(strings.TrimSpace(in.Hostname))
	if host == "" {
		return web.Invalid("hostname", "hostname is required")
	}
	path := strings.TrimSpace(in.Path)
	if path == "" {
		path = "/"
	}

	if _, err := services.Store(r).CreateRoute(r, store.RouteInput{
		AppID:       app.ID,
		Hostname:    host,
		Path:        path,
		StripPrefix: in.StripPrefix,
	}); errors.Is(err, store.ErrConflict) {
		return web.Invalid("hostname", "this hostname and path is already routed")
	} else if err != nil {
		return web.Fail(err)
	}
	if svc := services.From(r); svc != nil && svc.Proxy != nil {
		_ = svc.Proxy.Apply(r)
	}
	notifyApp(r, "route.create", app, host)
	return web.Redirect("/projects/" + app.ProjectID + "/apps/" + app.ID + "?tab=routing")
}

func DeleteRoute(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	routeID := r.PathValue("route")
	if err := services.Store(r).DeleteRoute(r, routeID); errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if err != nil {
		return web.Fail(err)
	}
	if svc := services.From(r); svc != nil && svc.Proxy != nil {
		_ = svc.Proxy.Apply(r)
	}
	notifyApp(r, "route.delete", app, routeID)
	return web.Redirect("/projects/" + app.ProjectID + "/apps/" + app.ID + "?tab=routing")
}

func EnableDeployHook(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	tok := panelauth.NewToken()
	if err := services.Store(r).SetAppDeployHook(r, app.ID, tok); err != nil {
		return web.Fail(err)
	}
	notifyApp(r, "deploy_hook.enable", app, "")
	return web.Redirect("/projects/" + app.ProjectID + "/apps/" + app.ID + "?tab=settings")
}

func DisableDeployHook(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	if err := services.Store(r).SetAppDeployHook(r, app.ID, ""); err != nil {
		return web.Fail(err)
	}
	notifyApp(r, "deploy_hook.disable", app, "")
	return web.Redirect("/projects/" + app.ProjectID + "/apps/" + app.ID + "?tab=settings")
}
