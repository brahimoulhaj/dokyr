package updates

import (
	"errors"
	"log/slog"
	"net/http"

	"go.laravel.com/web"

	"app/internal/brand"
	"app/internal/store"
	"app/internal/update"
	"app/models"
	"app/services"
	"app/teams"
)

type State struct {
	update.Info
	Auto bool `json:"auto"`
}

func Current(r *web.Request) (State, error) {
	info := currentInfo(r)
	v, _, err := services.Store(r).GetSetting(r, store.SettingUpdateAuto)

	return State{Info: info, Auto: v == "true"}, err
}

// Visible reports whether the user may see the panel's updates: on a multi-tenant panel they
// are the server's own.
func Visible(r *web.Request) bool {
	user := models.CurrentUser(r)
	return user != nil && (!services.From(r).MultiTenant || user.PlatformAdmin)
}

func Show(r *web.Request) *web.Response {
	if !Visible(r) {
		return web.Abort(http.StatusForbidden)
	}
	state, err := Current(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(state)
}

func Check(r *web.Request) *web.Response {
	if !Visible(r) {
		return web.Abort(http.StatusForbidden)
	}
	info := currentInfo(r)
	if u := services.From(r).Updater; u != nil {
		info = u.Check(r)
	}
	v, _, err := services.Store(r).GetSetting(r, store.SettingUpdateAuto)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(State{Info: info, Auto: v == "true"})
}

func Apply(r *web.Request) *web.Response {
	team := teams.FromContext(r)
	if !Visible(r) || team == nil || (team.Role != models.Owner && team.Role != models.Admin) {
		return web.Abort(http.StatusForbidden)
	}

	u := services.From(r).Updater
	if u == nil {
		return web.JSON(map[string]string{
			"message": "updates are not set up on this panel",
		}).WithStatus(http.StatusConflict)
	}

	info := u.Info()
	if err := u.Apply(r); err != nil {
		code := http.StatusBadGateway
		if errors.Is(err, update.ErrBusy) || errors.Is(err, update.ErrNoUpdate) || errors.Is(err, update.ErrDeploying) {
			code = http.StatusConflict
		}

		return web.JSON(map[string]string{"message": err.Error()}).WithStatus(code)
	}

	user := models.CurrentUser(r)
	if err := services.Store(r).AddEvent(r, store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     "panel.update",
		TargetType: "panel",
		TargetName: info.Latest,
		Detail:     info.Image + " → " + info.LatestImage,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "panel.update", "error", err)
	}

	state, err := Current(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(state).WithStatus(http.StatusAccepted)
}

func currentInfo(r *web.Request) update.Info {
	if u := services.From(r).Updater; u != nil {
		return u.Info()
	}

	return update.Info{
		Version: brand.Version,
		Status:  update.StatusIdle,
		Reason:  "updates are not set up on this panel",
	}
}
