package routes

import (
	"net/http"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/agents"
	"app/handlers/cliapi"
	"app/handlers/mcpendpoint"
	"app/handlers/registries"
	"app/handlers/routesview"
	"app/handlers/streams"
	"app/handlers/webhooks"
)

func API(route *routing.Router, cfg *config.Config) {
	route.Get("/version", version)
	route.Get("/meta", cliapi.Meta)
	route.Get("/health", cliapi.Health)
	route.Get("/proxy/ask", routesview.CertificatePermission)
	route.Post("/hooks/github", webhooks.GitHubPush)
	route.Get("/registry/token", registries.Token).Middleware(middleware.ThrottlePerMinute(120))
	route.Post("/registry/token", registries.Token).Middleware(middleware.ThrottlePerMinute(120))
	route.Post("/registry/events", webhooks.RegistryPush)
	route.Post("/hooks/deploy/{token}", webhooks.TriggerDeployHook).Middleware(middleware.ThrottlePerMinute(30))
	// Agent containers call their LLM provider through the panel with a token of their own.
	route.Handle("/agent-proxy/{id}/{path...}", http.HandlerFunc(agents.Proxy)).Limits(web.Limits{Body: 16 << 20})
	route.Handle("GET /agent-oauth/{token}/callback", http.HandlerFunc(agents.OAuthCallback)).Middleware(middleware.ThrottlePerMinute(60))
	route.Post("/cli/token", cliapi.CLIToken).Middleware(middleware.ThrottlePerMinute(15))

	route.Middleware(auth.Via(cliapi.TokenUser), cliapi.Scope{}).Group(func(route *routing.Router) {
		route.Get("/auth/me", cliapi.Me)
		route.Get("/mcp", mcpendpoint.Info)
		route.Post("/cli/logout", cliapi.CLILogout)

		route.Get("/projects", cliapi.ListProjects)
		route.Post("/projects", cliapi.CreateProject)
		route.Get("/projects/{id}/apps", cliapi.ListProjectApps)
		route.Post("/projects/{id}/apps", cliapi.CreateApp)
		route.Post("/projects/{id}/import/dokploy", cliapi.Panel).Limits(web.Limits{Body: 8 << 20, Fields: web.NoLimit})

		route.Get("/apps/{id}", cliapi.ShowApp)
		route.Post("/apps/{id}/deploy", cliapi.DeployApp)
		route.Post("/apps/{id}/start", cliapi.Panel)
		route.Post("/apps/{id}/stop", cliapi.Panel)
		route.Put("/apps/{id}/vpc", cliapi.Panel)
		route.Delete("/apps/{id}", cliapi.DeleteApp)
		route.Get("/apps/{id}/routes", cliapi.ListAppRoutes)
		route.Get("/apps/{id}/deployments", cliapi.ListAppDeployments)
		route.Post("/apps/{id}/deploy-hook", webhooks.EnableDeployHook)
		route.Delete("/apps/{id}/deploy-hook", webhooks.DisableDeployHook)

		route.Get("/vpcs", cliapi.Panel)

		route.Get("/deployments/active", cliapi.ListActiveDeployments)
		route.Get("/deployments/{id}", cliapi.ShowDeployment)
		route.Get("/deployments/{id}/log/stream", streams.DeploymentLog)

		route.Get("/databases", cliapi.ListDatabases)
		route.Get("/databases/{id}", cliapi.ShowDatabase)
		route.Delete("/databases/{id}", cliapi.DeleteDatabase)

		route.Get("/git-sources", cliapi.ListGitSources)
		route.Get("/registry/settings", cliapi.RegistrySettings)
	})
}

func version(*web.Request) *web.Response {
	return web.JSON(map[string]string{"laravel": laravel.Version})
}
