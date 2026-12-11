package streams

import (
	"errors"
	"net/http"

	"go.laravel.com/web"

	"app/handlers/passkeys"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/teams"
)

// HostTerminal guards the interactive host-shell WebSocket route.
// Admins must unlock the host terminal via password or passkey before upgrading.
func HostTerminal(r *web.Request) *web.Response {
	team := teams.FromContext(r)
	if team == nil || (team.Role != models.Owner && team.Role != models.Admin) {
		return web.Abort(http.StatusForbidden)
	}
	if !passkeys.HostUnlocked(r) {
		return web.JSON(map[string]string{
			"error":   "host_locked",
			"message": "unlock the host terminal before connecting",
		}).WithStatus(http.StatusForbidden)
	}

	return web.JSON(map[string]string{
		"error":   "executor_unavailable",
		"message": "interactive host terminal requires the single-binary host executor",
	}).WithStatus(http.StatusServiceUnavailable)
}

// AppTerminal guards the interactive container-shell WebSocket route for an app.
func AppTerminal(r *web.Request) *web.Response {
	if _, err := services.Store(r).GetApp(r, r.PathValue("id")); errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]string{
		"error":   "executor_unavailable",
		"message": "interactive container terminal requires the single-binary Docker executor",
	}).WithStatus(http.StatusServiceUnavailable)
}
