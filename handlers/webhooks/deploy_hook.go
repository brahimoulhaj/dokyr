package webhooks

import (
	"errors"
	"log/slog"
	"net/http"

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
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	orgID, err := st.OrgOf(r, "app", app.ID)
	if err != nil {
		return web.Fail(err)
	}
	scoped := store.WithOrg(r.Context(), orgID)

	dep, err := st.CreateDeployment(scoped, app.ID, "webhook", app.Image, app.Port, func(id string) string {
		return "/tmp/dokyr-deploy-" + id + ".log"
	})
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
