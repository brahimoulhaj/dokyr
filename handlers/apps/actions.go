package apps

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/event"
	"go.laravel.com/web"

	"app/events"
	panelauth "app/internal/auth"
	"app/internal/deploy"
	"app/internal/executor"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/teams"
)

func loadApp(r *web.Request) (store.App, *web.Response) {
	projectID := r.PathValue("id")
	appID := r.PathValue("app")
	st := services.Store(r)
	if err := st.InOrg(r, store.KindApp, appID); errors.Is(err, store.ErrNotFound) {
		return store.App{}, web.Abort(http.StatusNotFound)
	} else if err != nil {
		return store.App{}, web.Fail(err)
	}
	app, err := st.GetApp(r, appID)
	if err != nil {
		return store.App{}, web.Fail(err)
	}
	if app.ProjectID != projectID {
		return store.App{}, web.Abort(http.StatusNotFound)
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

func actionResult(r *web.Request, destination string) *web.Response {
	if r.URL.Query().Get("bulk") == "1" {
		return web.JSON(map[string]bool{"ok": true})
	}
	return web.Redirect(destination)
}

// runtimeFailure answers a refused or failed container action with the panel's own words:
// what the user can fix is said as it is, anything else points at the panel log.
func runtimeFailure(r *web.Request, app store.App, err error) *web.Response {
	var message string
	switch {
	case errors.Is(err, store.ErrNotFound):
		return web.Abort(http.StatusNotFound)
	case errors.Is(err, deploy.ErrBusy), errors.Is(err, deploy.ErrNotCancellable), errors.Is(err, deploy.ErrNoRollback):
		message = err.Error()
	case errors.Is(err, deploy.ErrNotDeployed):
		message = "deploy the app first"
	default:
		slog.ErrorContext(r, "container action", "app", app.ID, "error", err)
		message = "the container host could not complete the action; see the panel log"
	}
	if r.URL.Query().Get("bulk") == "1" {
		return web.Invalid("deploy", message)
	}
	return web.Redirect("/projects/"+app.ProjectID+"/apps/"+app.ID).With("status", "deploy-error: "+message)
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
			return runtimeFailure(r, app, err)
		}
		notifyApp(r, "app.deploy", app, dep.ID)
		return actionResult(r, "/projects/"+app.ProjectID+"/apps/"+app.ID+"?tab=deployments")
	}

	// Fallback when runtime deployer is disabled (e.g., APP_ENV=testing).
	dep, err := services.Store(r).CreateDeployment(r, app.ID, "manual", app.Image, app.Port, func(id string) string {
		return "/tmp/dokyr-deploy-" + id + ".log"
	})
	if err != nil {
		return web.Fail(err)
	}
	notifyApp(r, "app.deploy", app, dep.ID)
	return actionResult(r, "/projects/"+app.ProjectID+"/apps/"+app.ID+"?tab=deployments")
}

func queueControl(r *web.Request, app store.App, kind, label string) *web.Response {
	href := "/projects/" + app.ProjectID + "/apps/" + app.ID
	_, err := services.Store(r).QueuePanelJob(r, store.PanelJob{UserID: models.CurrentUser(r).ID, Kind: kind, Resource: app.ID, Label: label + app.Name, Href: href})
	if errors.Is(err, store.ErrConflict) {
		return runtimeFailure(r, app, deploy.ErrBusy)
	}
	if err != nil {
		return web.Fail(err)
	}
	return actionResult(r, href)
}
func Stop(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	if svc := services.From(r); svc != nil && svc.Deployer != nil {
		return queueControl(r, app, "app.stop", "Stop ")
	} else {
		if err := services.Store(r).SetAppDesiredState(r, app.ID, store.StateStopped); err != nil {
			return web.Fail(err)
		}
	}
	notifyApp(r, "app.stop", app, "")
	return actionResult(r, "/projects/"+app.ProjectID+"/apps/"+app.ID)
}

func Start(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	if svc := services.From(r); svc != nil && svc.Deployer != nil {
		return queueControl(r, app, "app.start", "Start ")
	} else {
		if err := services.Store(r).SetAppDesiredState(r, app.ID, store.StateRunning); err != nil {
			return web.Fail(err)
		}
	}
	notifyApp(r, "app.start", app, "")
	return actionResult(r, "/projects/"+app.ProjectID+"/apps/"+app.ID)
}

func Restart(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	if svc := services.From(r); svc != nil && svc.Deployer != nil {
		return queueControl(r, app, "app.restart", "Restart ")
	}
	notifyApp(r, "app.restart", app, "")
	return actionResult(r, "/projects/"+app.ProjectID+"/apps/"+app.ID)
}

func Rollback(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	depID := r.PathValue("dep")
	if fail := checkAppDeployment(r, app.ID, depID); fail != nil {
		return fail
	}
	if svc := services.From(r); svc != nil && svc.Deployer != nil {
		if _, err := svc.Deployer.Rollback(r, depID); err != nil {
			return runtimeFailure(r, app, err)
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
	if fail := checkAppDeployment(r, app.ID, depID); fail != nil {
		return fail
	}
	redirect := web.Redirect("/projects/" + app.ProjectID + "/apps/" + app.ID + "?tab=deployments")
	svc := services.From(r)
	if svc == nil || svc.Deployer == nil {
		if r.ExpectsJSON() {
			return web.Abortf(http.StatusServiceUnavailable, "the deploy service is not running")
		}
		return redirect.With("status", "deploy-error: the deploy service is not running")
	}
	if err := svc.Deployer.Cancel(depID); err != nil {
		if !errors.Is(err, deploy.ErrNotCancellable) {
			return web.Fail(err)
		}
		if r.ExpectsJSON() {
			return web.Abortf(http.StatusConflict, "%s", err)
		}
		return redirect.With("status", "deploy-error: "+err.Error())
	}
	notifyApp(r, "deployment.cancel", app, depID)
	if r.ExpectsJSON() {
		return web.NoContent()
	}
	return redirect
}

func checkAppDeployment(r *web.Request, appID, deploymentID string) *web.Response {
	dep, err := services.Store(r).GetDeployment(r, deploymentID)
	if errors.Is(err, store.ErrNotFound) || err == nil && dep.AppID != appID {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}
	return nil
}

func StreamLogs(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	process := r.URL.Query().Get("process")
	svc := services.From(r)
	if svc == nil || svc.Deployer == nil {
		return web.Abort(http.StatusServiceUnavailable)
	}

	return (web.EventStream{
		KeepAlive:       15 * time.Second,
		WithoutEndEvent: true,
		Stream: func(send func(web.Event) error) error {
			return svc.Deployer.StreamLogs(r.Context(), app.ID, process, executor.LogOptions{
				Tail:   200,
				Follow: true,
			}, func(line executor.LogLine) {
				_ = send(web.Event{Name: "log", Data: map[string]any{
					"text": line.Text, "stream": line.Stream, "time": line.Time,
				}})
			})
		},
	}).Response()
}

type envInput struct {
	Raw         string                       `json:"raw"`
	Environment *map[string]string           `json:"environment"`
	Meta        *map[string]store.EnvVarMeta `json:"environment_meta"`
	Order       *[]string                    `json:"environment_order"`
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
	if in.Environment == nil && in.Meta == nil {
		in.Environment = &env
	} else if in.Order != nil {
		order = *in.Order
	} else {
		order = app.EnvOrder
	}
	upd.Environment, upd.EnvMeta = store.MergeEnvironment(app.Environment, app.EnvMeta, in.Environment, in.Meta)
	if message := environmentProblem(upd.Environment); message != "" {
		return web.Invalid("environment", message)
	}
	if err := store.ValidateEnvMeta(upd.Environment, upd.EnvMeta); err != nil {
		return web.Invalid("environment", err.Error())
	}
	if err := store.ValidateEnvOrder(order); err != nil {
		return web.Invalid("environment", err.Error())
	}
	upd.EnvOrder = order
	if _, err := services.Store(r).UpdateApp(r, app.ID, upd); err != nil {
		return web.Fail(err)
	}
	notifyApp(r, "app.env.update", app, "")
	return settingsRedirect(r, app).With("status", "env-updated")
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

	if err := store.ValidateAppMounts(in.Mounts); err != nil {
		return web.Invalid("mounts", err.Error())
	}

	upd := appInputFrom(app)
	upd.Mounts = in.Mounts
	if denied := authorizeAppChanges(r, appInputFrom(app), upd); denied != nil {
		return denied
	}
	if _, err := services.Store(r).UpdateApp(r, app.ID, upd); err != nil {
		return web.Fail(err)
	}
	notifyApp(r, "app.mounts.update", app, "")
	return settingsRedirect(r, app).With("status", "mounts-updated")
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
	if err := store.ValidateAppProcesses(clean); err != nil {
		return web.Invalid("processes", err.Error())
	}

	upd := appInputFrom(app)
	upd.Processes = clean
	if denied := authorizeAppChanges(r, appInputFrom(app), upd); denied != nil {
		return denied
	}
	if _, err := services.Store(r).UpdateApp(r, app.ID, upd); err != nil {
		return web.Fail(err)
	}
	notifyApp(r, "app.processes.update", app, "")
	return settingsRedirect(r, app).With("status", "processes-updated")
}

type healthCheckInput struct {
	store.HealthCheck
	Drain *int `json:"drain"`
}

// healthCheckProblem says what is wrong with h, or "". It trims the path.
func healthCheckProblem(h *store.HealthCheck) string {
	inRange := func(name string, v, lo, hi int) string {
		if v < lo || v > hi {
			return fmt.Sprintf("%s must be between %d and %d", name, lo, hi)
		}
		return ""
	}
	h.Path = strings.TrimSpace(h.Path)
	if message := inRange("drain", h.Drain, 0, 300); message != "" {
		return message
	}
	switch h.Type {
	case store.HealthTCP, store.HealthRunning:
	case store.HealthHTTP:
		if !strings.HasPrefix(h.Path, "/") || len(h.Path) > 512 || strings.ContainsFunc(h.Path, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
			return "path must start with / and hold no spaces"
		}
		if h.ExpectedStatus != 0 {
			if message := inRange("expected status", h.ExpectedStatus, 100, 599); message != "" {
				return message
			}
		}
	default:
		return "type must be tcp, http or running"
	}
	if h.Type == store.HealthRunning {
		return inRange("time to stay up", h.StartPeriod, 1, 900)
	}
	for _, message := range []string{
		inRange("interval", h.Interval, 1, 300),
		inRange("timeout", h.Timeout, 1, 60),
		inRange("retries", h.Retries, 1, 20),
		inRange("start period", h.StartPeriod, 0, 900),
	} {
		if message != "" {
			return message
		}
	}
	return ""
}

func UpdateHealthCheck(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	body, err := r.Bind[healthCheckInput]()
	if err != nil {
		return web.Fail(err)
	}
	hc := body.HealthCheck
	// Drain is optional: a client that does not send it gets the default, not 0.
	hc.Drain = store.DefaultDrain
	if body.Drain != nil {
		hc.Drain = *body.Drain
	}
	if message := healthCheckProblem(&hc); message != "" {
		return web.Invalid("type", message)
	}

	if err := services.Store(r).SetAppHealthCheck(r, app.ID, hc); err != nil {
		return web.Fail(err)
	}
	notifyApp(r, "app.health.update", app, hc.Type)
	return settingsRedirect(r, app).With("status", "health-updated")
}

type routeInput struct {
	AppID       string `json:"app_id"`
	Hostname    string `json:"hostname"`
	Path        string `json:"path"`
	StripPrefix bool   `json:"strip_prefix"`
	TLSMode     string `json:"tls_mode"`
}

func AddRoute(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	return saveRoute(r, app, "", appURL(app)+"?tab=routing")
}

func UpdateRoute(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	routeID := r.PathValue("route")
	if fail := checkAppRoute(r, app.ID, routeID); fail != nil {
		return fail
	}
	return saveRoute(r, app, routeID, appURL(app)+"?tab=routing")
}

func saveRoute(r *web.Request, app store.App, routeID, destination string) *web.Response {
	in, err := r.Bind[routeInput]()
	if err != nil {
		return web.Fail(err)
	}
	return writeRoute(r, app, routeID, destination, in)
}

func writeRoute(r *web.Request, app store.App, routeID, destination string, in routeInput) *web.Response {
	if fail := saveAppRoute(r, app, routeID, in); fail != nil {
		return fail
	}
	return web.Redirect(destination)
}

// saveAppRoute validates and stores one route of an app, nil when it is saved.
func saveAppRoute(r *web.Request, app store.App, routeID string, in routeInput) *web.Response {
	var err error
	st := services.Store(r)
	var current *store.Route
	if routeID != "" {
		rt, err := st.GetRoute(r, routeID)
		if err != nil {
			return web.Fail(err)
		}
		current = &rt
	}
	host, path, fail := ResolveRoute(r, current, in.Hostname, in.Path, in.TLSMode)
	if fail != nil {
		return fail
	}
	input := store.RouteInput{
		AppID:       app.ID,
		Hostname:    host,
		Path:        path,
		StripPrefix: in.StripPrefix && path != "/",
		TLSMode:     in.TLSMode,
	}
	action := "route.create"
	if routeID == "" {
		_, err = st.CreateRoute(r, input)
	} else {
		action = "route.update"
		_, err = st.UpdateRoute(r, routeID, input)
	}
	if errors.Is(err, store.ErrConflict) {
		return web.Invalid("hostname", host+" already routes "+path)
	} else if err != nil {
		return web.Fail(err)
	}
	if svc := services.From(r); svc != nil && svc.Proxy != nil {
		services.QueueProxy(r)
	}
	notifyApp(r, action, app, host)
	return nil
}

func DeleteRoute(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	routeID := r.PathValue("route")
	if fail := checkAppRoute(r, app.ID, routeID); fail != nil {
		return fail
	}
	return removeRoute(r, app, routeID, appURL(app)+"?tab=routing")
}

func removeRoute(r *web.Request, app store.App, routeID, destination string) *web.Response {
	if err := services.Store(r).DeleteRoute(r, routeID); errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if err != nil {
		return web.Fail(err)
	}
	if svc := services.From(r); svc != nil && svc.Proxy != nil {
		services.QueueProxy(r)
	}
	notifyApp(r, "route.delete", app, routeID)
	return web.Redirect(destination)
}

func checkAppRoute(r *web.Request, appID, routeID string) *web.Response {
	route, err := services.Store(r).GetRoute(r, routeID)
	if errors.Is(err, store.ErrNotFound) || err == nil && route.AppID != appID {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}
	return nil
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
	return settingsRedirect(r, app)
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
	return settingsRedirect(r, app)
}
