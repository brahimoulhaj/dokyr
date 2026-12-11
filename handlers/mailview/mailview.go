package mailview

import (
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/models"
	"app/services"
	"app/teams"
)

type Query struct {
	Tab    string `json:"tab"`
	Domain string `json:"domain"`
}

func Index(r *web.Request) *web.Response {
	st := services.Store(r)
	server, err := st.GetMailServer(r)
	if err != nil {
		return web.Fail(err)
	}
	domains, err := st.ListMailDomains(r)
	if err != nil {
		return web.Fail(err)
	}

	q, err := r.Query[Query]()
	if err != nil {
		return web.Fail(err)
	}
	tab := "domains"
	if q.Tab == "server" {
		tab = "server"
	}

	return inertia.Render("Mail", inertia.Props{
		"tab":     tab,
		"server":  server,
		"domains": domains,
	})
}

func Operation(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}

	return web.JSON(map[string]any{
		"operation": nil,
	}).WithHeader("Cache-Control", "no-store")
}

func OperationLog(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}

	return web.Text("").WithHeader("Cache-Control", "no-store")
}

func isAdmin(r *web.Request) bool {
	team := teams.FromContext(r)

	return team != nil && (team.Role == models.Owner || team.Role == models.Admin)
}
