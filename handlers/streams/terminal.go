package streams

import (
	"net/http"

	"go.laravel.com/web"

	"app/handlers/passkeys"
	"app/models"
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
