package webhooks

import (
	"errors"
	"log/slog"
	"net/http"

	"go.laravel.com/config"
	"go.laravel.com/event"
	"go.laravel.com/web"

	"app/events"
	panelauth "app/internal/auth"
	"app/internal/store"
	"app/services"
)

func EnableDeployHook(r *web.Request) *web.Response {
	appID := r.PathValue("id")
	st := services.Store(r)
	if _, err := st.GetApp(r, appID); errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if err != nil {
		return web.Fail(err)
	}

	token := panelauth.NewToken()
	if err := st.SetAppDeployHook(r, appID, token); err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]string{
		"token": token,
		"path":  "/api/hooks/deploy/" + token,
	})
}

func DisableDeployHook(r *web.Request) *web.Response {
	appID := r.PathValue("id")
	st := services.Store(r)
	if _, err := st.GetApp(r, appID); errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if err != nil {
		return web.Fail(err)
	}

	if err := st.SetAppDeployHook(r, appID, ""); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func TriggerDeployHook(r *web.Request) *web.Response {
	token := r.PathValue("token")
	if token == "" {
		return web.Abort(http.StatusNotFound)
	}

	st := services.Store(r)
	app, err := st.AppByDeployHook(r, token)
	if errors.Is(err, store.ErrNotFound) {
		return web.JSON(map[string]string{"message": "no app has this deploy webhook; it may have been turned off or replaced"}).WithStatus(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	orgID, err := st.OrgOf(r, "app", app.ID)
	if err != nil {
		return web.Fail(err)
	}
	scoped := store.WithOrg(r.Context(), orgID)

	hook, err := readHookEvent(r.Request)
	if err != nil {
		return web.JSON(map[string]string{"message": err.Error()}).WithStatus(http.StatusUnprocessableEntity)
	}
	trigger := "webhook"
	switch hook.kind {
	case "ping":
		return web.JSON(map[string]string{"status": "ok", "app": app.Name})
	case "push":
		if reason := ignoredPush(app, hook); reason != "" {
			return ignored(reason)
		}
		trigger = "push"
	case "call":
		if hook.tag != "" {
			if app.SourceType != store.SourceImage {
				return web.JSON(map[string]string{"message": "tag is for image apps; a Git app deploys its branch"}).WithStatus(http.StatusUnprocessableEntity)
			}
			if !tagRe.MatchString(hook.tag) {
				return web.JSON(map[string]string{"message": "tag must be an image tag like 1.4.2 or sha-3f2a9c1"}).WithStatus(http.StatusUnprocessableEntity)
			}
			app.Image = withTag(app.Image, hook.tag)
			if err := st.SetAppImage(scoped, app.ID, app.Image); err != nil {
				return web.Fail(err)
			}
		}
	default:
		return ignored(hook.kind + " events do not deploy; send push events")
	}

	var dep store.Deployment
	if runtime := services.From(r).Deployer; runtime != nil {
		var queued bool
		dep, queued, err = runtime.DeployOrQueue(scoped, app.ID, trigger)
		if err == nil && queued {
			return web.JSON(map[string]string{"status": "queued", "app_id": app.ID}).WithStatus(http.StatusAccepted)
		}
	} else if config.From(r).App.Env == "testing" {
		dep, err = st.CreateDeployment(scoped, app.ID, trigger, app.Image, app.Port, func(id string) string {
			return "/tmp/dokyr-deploy-" + id + ".log"
		})
	} else {
		return web.Abort(http.StatusServiceUnavailable)
	}
	if err != nil {
		return web.Fail(err)
	}

	if err := st.AddEvent(scoped, store.Event{
		OrgID:      orgID,
		Actor:      "deploy-hook",
		Action:     "deploy_hook.trigger",
		TargetType: "app",
		TargetID:   app.ID,
		TargetName: app.Name,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "deploy_hook.trigger", "error", err)
	}

	_ = event.Dispatch(r, events.ResourceChanged{
		OrgID:    orgID,
		Resource: "deployments",
		ID:       dep.ID,
	})

	return web.JSON(map[string]any{
		"deployment_id": dep.ID,
		"app_id":        app.ID,
		"status":        dep.Status,
	}).WithStatus(http.StatusAccepted)
}

func ignored(reason string) *web.Response {
	return web.JSON(map[string]string{"status": "ignored", "reason": reason})
}

func ignoredPush(app store.App, hook hookEvent) string {
	switch {
	case app.SourceType != store.SourceGit:
		return "the app deploys an image, not a Git branch; call the webhook from CI instead"
	case hook.branch == "":
		return "not a branch push (a tag?)"
	case hook.delete:
		return "the branch was deleted"
	case hook.branch != app.Git.Branch:
		return "push to " + hook.branch + "; the app deploys " + app.Git.Branch
	case hook.filesKnown && !watchMatch(app.WatchPaths, hook.files):
		return "the push changed nothing under the app's watch paths"
	case seenPush(app.ID, hook.after):
		return "this commit is already being deployed"
	}
	return ""
}
