package settings

import (
	"net/http"

	"go.laravel.com/web"

	"app/models"
	"app/services"
	"app/teams"
)

// Data binds the original panel actions to the Laravel session and resolved team.
func Data(pattern string) web.Handler {
	return func(r *web.Request) *web.Response {
		user, team := models.CurrentUser(r), teams.FromContext(r)
		if user == nil || team == nil || r.Header.Get("Authorization") != "" {
			return web.Abort(http.StatusForbidden)
		}
		return web.WrapHandler(services.Panel(r).BrowserSettings(pattern, teams.Actor(r), r.Session().ID()))(r)
	}
}
