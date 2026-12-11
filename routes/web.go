package routes

import (
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/activity"
	"app/handlers/apps"
	"app/handlers/backups"
	"app/handlers/cliauth"
	"app/handlers/cronjobs"
	"app/handlers/currentorg"
	"app/handlers/dashboard"
	"app/handlers/databases"
	"app/handlers/githubauth"
	"app/handlers/gitsources"
	"app/handlers/hostterminal"
	"app/handlers/invites"
	"app/handlers/mailview"
	"app/handlers/mcpendpoint"
	"app/handlers/oauthauth"
	"app/handlers/oauthserver"
	"app/handlers/onboarding"
	"app/handlers/passkeys"
	"app/handlers/passwords"
	"app/handlers/projects"
	"app/handlers/queue"
	"app/handlers/registries"
	"app/handlers/routesview"
	"app/handlers/search"
	"app/handlers/sessions"
	"app/handlers/settings"
	"app/handlers/setup"
	"app/handlers/storageview"
	"app/handlers/streams"
	"app/handlers/tokens"
	"app/handlers/updates"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/invite", invites.Show).Name("invite")
	route.Post("/invite", invites.Store)
	route.Handle("/mcp", mcpendpoint.Handler()).Without(middleware.ValidateCSRFToken{})
	route.Get("/.well-known/oauth-protected-resource", oauthserver.ProtectedResourceMetadata)
	route.Get("/.well-known/oauth-protected-resource/mcp", oauthserver.ProtectedResourceMetadata)
	route.Get("/.well-known/oauth-authorization-server", oauthserver.AuthorizationServerMetadata)
	route.Post("/oauth/register", oauthserver.Register).Without(middleware.ValidateCSRFToken{}).Middleware(middleware.ThrottlePerMinute(15))
	route.Post("/oauth/token", oauthserver.Token).Without(middleware.ValidateCSRFToken{}).Middleware(middleware.ThrottlePerMinute(30))
	route.Post("/oauth/revoke", oauthserver.Revoke).Without(middleware.ValidateCSRFToken{}).Middleware(middleware.ThrottlePerMinute(30))
	route.Get("/api/auth/methods", githubauth.Methods)
	route.Post("/api/auth/github/start", githubauth.Start).Middleware(middleware.ThrottlePerMinute(15))
	route.Get(githubauth.CallbackPath, githubauth.Callback)

	route.Middleware(auth.RedirectIfAuthenticated{}).Group(func(route *routing.Router) {
		route.Get("/setup", setup.Create).Name("setup")
		route.Post("/setup", setup.Store)
		route.Get("/login", sessions.Create).Name("login")
		route.Post("/login", sessions.Store)

		route.Middleware(middleware.ThrottlePerMinute(15)).Group(func(route *routing.Router) {
			route.Post("/auth/passkeys/login/begin", passkeys.BeginLogin)
			route.Post("/auth/passkeys/login/finish", passkeys.FinishLogin)
		})
	})

	route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
		route.Get("/", dashboard.Show).Name("dashboard")
		route.Get("/activity", activity.Index).Name("activity.index")
		route.Get("/projects", projects.Index).Name("projects.index")
		route.Post("/projects", projects.Store).Name("projects.store")
		route.Get("/projects/{id}", projects.Show).Name("projects.show")
		route.Patch("/projects/{id}", projects.Update).Name("projects.update")
		route.Delete("/projects/{id}", projects.Destroy).Name("projects.destroy")
		route.Get("/projects/{id}/new", apps.Create).Name("apps.create")
		route.Post("/projects/{id}/apps", apps.Store).Name("apps.store")
		route.Get("/projects/{id}/apps/{app}", apps.Show).Name("apps.show")
		route.Patch("/projects/{id}/apps/{app}", apps.Update).Name("apps.update")
		route.Delete("/projects/{id}/apps/{app}", apps.Destroy).Name("apps.destroy")
		route.Post("/projects/{id}/apps/{app}/deploy", apps.Deploy).Name("apps.deploy")
		route.Post("/projects/{id}/apps/{app}/stop", apps.Stop).Name("apps.stop")
		route.Post("/projects/{id}/apps/{app}/start", apps.Start).Name("apps.start")
		route.Post("/projects/{id}/apps/{app}/restart", apps.Restart).Name("apps.restart")
		route.Post("/projects/{id}/apps/{app}/deployments/{dep}/rollback", apps.Rollback).Name("apps.deployments.rollback")
		route.Post("/projects/{id}/apps/{app}/deployments/{dep}/cancel", apps.CancelDeployment).Name("apps.deployments.cancel")
		route.Get("/projects/{id}/apps/{app}/logs/stream", apps.StreamLogs).Name("apps.logs.stream")
		route.Put("/projects/{id}/apps/{app}/environment", apps.UpdateEnvironment).Name("apps.environment.update")
		route.Put("/projects/{id}/apps/{app}/mounts", apps.UpdateMounts).Name("apps.mounts.update")
		route.Put("/projects/{id}/apps/{app}/processes", apps.UpdateProcesses).Name("apps.processes.update")
		route.Put("/projects/{id}/apps/{app}/health", apps.UpdateHealthCheck).Name("apps.health.update")
		route.Post("/projects/{id}/apps/{app}/routes", apps.AddRoute).Name("apps.routes.store")
		route.Delete("/projects/{id}/apps/{app}/routes/{route}", apps.DeleteRoute).Name("apps.routes.destroy")
		route.Post("/projects/{id}/apps/{app}/deploy-hook", apps.EnableDeployHook).Name("apps.deploy-hook.enable")
		route.Delete("/projects/{id}/apps/{app}/deploy-hook", apps.DisableDeployHook).Name("apps.deploy-hook.disable")
		route.Get("/databases", databases.Index).Name("databases.index")
		route.Post("/databases", databases.Store).Name("databases.store")
		route.Get("/databases/{id}", databases.Show).Name("databases.show")
		route.Delete("/databases/{id}", databases.Destroy).Name("databases.destroy")
		route.Post("/databases/{id}/start", databases.Start).Name("databases.start")
		route.Post("/databases/{id}/stop", databases.Stop).Name("databases.stop")
		route.Post("/databases/{id}/restart", databases.Restart).Name("databases.restart")
		route.Post("/databases/{id}/backups", databases.RunBackup).Name("databases.backups.store")
		route.Put("/databases/{id}/public", databases.UpdatePublicAccess).Name("databases.public.update")
		route.Get("/routing", routesview.Index).Name("routing.index")
		route.Post("/routing", routesview.Store).Name("routing.store")
		route.Delete("/routing/{id}", routesview.Destroy).Name("routing.destroy")
		route.Redirect("/domains", "/routing")
		route.Get("/mail", mailview.Index).Name("mail.index")
		route.Put("/mail/server", mailview.UpdateServer).Name("mail.server.update")
		route.Post("/mail/domains", mailview.StoreDomain).Name("mail.domains.store")
		route.Delete("/mail/domains/{id}", mailview.DestroyDomain).Name("mail.domains.destroy")
		route.Get("/mail/server/operation", mailview.Operation).Name("mail.operation")
		route.Get("/mail/server/operation/log", mailview.OperationLog).Name("mail.operation.log")
		route.Get("/storage", storageview.Index).Name("storage.index")
		route.Put("/storage/object-store", storageview.UpdateObjectStore).Name("storage.object-store.update")
		route.Post("/storage/connections", storageview.StoreConnection).Name("storage.connections.store")
		route.Delete("/storage/connections/{id}", storageview.DestroyConnection).Name("storage.connections.destroy")
		route.Get("/registry", registries.Index).Name("registry.index")
		route.Post("/registry", registries.Store).Name("registry.store")
		route.Delete("/registry/{id}", registries.Destroy).Name("registry.destroy")
		route.Get("/registry/builtin", registries.Builtin).Name("registry.builtin")
		route.Put("/registry/builtin", registries.UpdateBuiltin).Name("registry.builtin.update")
		route.Post("/registry/builtin/tokens", registries.StoreToken).Name("registry.builtin.tokens.store")
		route.Delete("/registry/builtin/tokens/{id}", registries.DestroyToken).Name("registry.builtin.tokens.destroy")
		route.Get("/git", gitsources.Index).Name("git.index")
		route.Post("/git", gitsources.Store).Name("git.store")
		route.Delete("/git/{id}", gitsources.Destroy).Name("git.destroy")
		route.Get("/backups", backups.Index).Name("backups.index")
		route.Get("/cron", cronjobs.Index).Name("cron.index")
		route.Post("/cron", cronjobs.Store).Name("cron.store")
		route.Patch("/cron/{id}", cronjobs.Update).Name("cron.update")
		route.Delete("/cron/{id}", cronjobs.Destroy).Name("cron.destroy")
		route.Get("/tokens", tokens.Index).Name("tokens.index")
		route.Post("/tokens", tokens.Store).Name("tokens.store")
		route.Delete("/tokens/{id}", tokens.Destroy).Name("tokens.destroy")
		route.Delete("/tokens/grants/{id}", tokens.DestroyGrant).Name("tokens.grants.destroy")
		route.Get("/settings", settings.Show).Name("settings.show")
		route.Patch("/settings/general", settings.UpdateGeneral).Name("settings.general.update")
		route.Patch("/settings/builds", settings.UpdateBuilds).Name("settings.builds.update")
		route.Post("/settings/users/invite", settings.InviteUser).Name("settings.users.invite")
		route.Delete("/settings/users/invites/{id}", settings.DestroyInvite).Name("settings.invites.destroy")
		route.Post("/settings/orgs", settings.CreateOrg).Name("settings.orgs.store")
		route.Delete("/settings/passkeys/{id}", settings.DestroyPasskey).Name("settings.passkeys.destroy")
		route.Post("/settings/notifications/channels", settings.StoreNotificationChannel).Name("settings.notifications.store")
		route.Delete("/settings/notifications/channels/{id}", settings.DestroyNotificationChannel).Name("settings.notifications.destroy")
		route.Get("/search", search.Index).Name("search")
		route.Get("/queue", queue.Index).Name("queue.index")
		route.Get("/queue/deployments/{id}", queue.ShowDeployment).Name("queue.deployments.show")
		route.Get("/deployments/{id}/log/stream", streams.DeploymentLog).Name("deployments.log.stream")
		route.Get("/ws/host-terminal", streams.HostTerminal).Name("ws.host-terminal")
		route.Get("/ws/apps/{id}/terminal", streams.AppTerminal).Name("ws.apps.terminal")
		route.Get("/updates", updates.Show).Name("updates.show")
		route.Post("/updates/check", updates.Check).Name("updates.check")
		route.Post("/updates/apply", updates.Apply).Name("updates.apply")
		route.Get("/host-terminal", hostterminal.Show).Name("host-terminal.show")
		route.Post("/host-terminal/unlock", hostterminal.Unlock).Middleware(middleware.ThrottlePerMinute(10))
		route.Get("/onboarding", onboarding.Show).Name("onboarding")
		route.Post("/onboarding/complete", onboarding.Store).Name("onboarding.complete")
		route.Post("/logout", sessions.Destroy).Name("logout")
		route.Put("/org", currentorg.Update).Name("org")
		route.Get("/password", passwords.Edit).Name("password.edit")
		route.Put("/password", passwords.Update).Name("password.update")
		route.Get("/cli/authorize", cliauth.Show).Name("cli.authorize")
		route.Post("/cli/authorize", cliauth.Store).Middleware(middleware.ThrottlePerMinute(15))
		route.Get("/oauth/authorize", oauthauth.Show).Name("oauth.authorize")
		route.Post("/oauth/authorize", oauthauth.Store).Middleware(middleware.ThrottlePerMinute(15))

		route.Middleware(middleware.ThrottlePerMinute(15)).Group(func(route *routing.Router) {
			route.Post("/auth/passkeys/host-unlock/begin", passkeys.BeginHostUnlock)
			route.Post("/auth/passkeys/host-unlock/finish", passkeys.FinishHostUnlock)
			route.Post("/auth/passkeys/confirm/begin", passkeys.BeginConfirm)
			route.Post("/auth/passkeys/confirm/finish", passkeys.FinishConfirm)
		})
	})

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
