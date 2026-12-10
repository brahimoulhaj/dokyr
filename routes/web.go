package routes

import (
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/currentorg"
	"app/handlers/dashboard"
	"app/handlers/invites"
	"app/handlers/sessions"
	"app/handlers/setup"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/invite", invites.Show).Name("invite")
	route.Post("/invite", invites.Store)

	route.Middleware(auth.RedirectIfAuthenticated{}).Group(func(route *routing.Router) {
		route.Get("/setup", setup.Create).Name("setup")
		route.Post("/setup", setup.Store)
		route.Get("/login", sessions.Create).Name("login")
		route.Post("/login", sessions.Store)
	})

	route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
		route.Get("/", dashboard.Show).Name("dashboard")
		route.Post("/logout", sessions.Destroy).Name("logout")
		route.Put("/org", currentorg.Update).Name("org")
	})

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
