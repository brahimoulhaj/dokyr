package settings

import (
	"net/http"

	"go.laravel.com/web"

	"app/internal/store"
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
		svc := services.From(r)
		api := svc.SettingsAPI
		if api == nil {
			api = svc.PanelAPI(services.Store(r), svc.MCPPublicURL, store.BuildLimits{Concurrent: 1})
		}
		actor := store.User{ID: user.ID, Email: user.Email, Role: string(team.Role), PlatformAdmin: user.PlatformAdmin, Suspended: team.Suspended}
		return web.WrapHandler(api.BrowserSettings(pattern, actor, r.Session().ID()))(r)
	}
}
