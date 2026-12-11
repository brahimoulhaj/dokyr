package backups

import (
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/models"
	"app/services"
	"app/teams"
)

func Index(r *web.Request) *web.Response {
	team := teams.FromContext(r)
	if team == nil || (team.Role != models.Owner && team.Role != models.Admin) {
		return web.Abort(http.StatusForbidden)
	}

	st := services.Store(r)
	s3Conns, err := st.ListS3Connections(r)
	if err != nil {
		return web.Fail(err)
	}
	orphans, err := st.ListOrphanDBBackups(r)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Backups", inertia.Props{
		"s3_connections": s3Conns,
		"orphan_backups": orphans,
	})
}
