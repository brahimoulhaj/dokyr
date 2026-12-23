package bootstrap

import (
	"context"
	"net"
	"slices"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/inertia"
	"go.laravel.com/middleware"
	"go.laravel.com/web"

	"app/commands"
	"app/database/migrations"
	"app/database/schema"
	"app/database/seeders"
	"app/events"
	"app/handlers/queue"
	"app/handlers/setup"
	"app/handlers/updates"
	"app/internal/brand"
	"app/internal/proxy"
	"app/internal/registry"
	"app/internal/store"
	"app/jobs"
	"app/listeners"
	"app/models"
	"app/resources"
	"app/routes"
	"app/services"
	"app/support/security"
	"app/teams"
)

func Options() laravel.Options {
	return laravel.Options{
		Routes: laravel.Routes{
			Web:      routes.Web,
			API:      routes.API,
			Channels: routes.Channels,
			Health:   "/up",
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			// Trust loopback reverse proxies (Herd/Valet/Caddy on the same host) so
			// X-Forwarded-Proto keeps redirects on https:// without trusting Docker
			// bridge networks that app containers share.
			m.Proxies = []string{"127.0.0.1", "::1"}
			for i, handler := range m.Global {
				if hosts, ok := handler.(middleware.TrustHosts); ok {
					m.Global[i] = panelHosts{hosts}
				}
			}
			// An empty vpc is an isolated workload, while null keeps the project's shared network.
			m.Replace(middleware.ConvertEmptyStrings{Except: []string{"vpc"}})
			m.Global.Append(security.Headers{})

			m.Web.Append(auth.Session[models.User]{})
			m.Web.Append(setup.RequireOwner{})
			m.Web.Append(teams.Resolve{})

			m.Web.Append(panelInertia{})
		},
		Views: resources.Views,

		Drivers:    []db.Driver{sqlite.Driver},
		Migrations: migrations.All,
		Schema:     schema.Dumps,
		Seeders:    seeders.All,

		Commands:  commands.All,
		Schedule:  commands.Schedule,
		Ticks:     []laravel.Tick{services.WatchAlerts},
		Listeners: listeners.All,
		Jobs:      jobs.All,

		Services: laravel.BuildServices(services.New),
	}
}

// Caddy applies panel domain changes immediately, while APP_URL stays at the
// installation address. Allow only the exact saved name in addition to Laravel's defaults.
type panelHosts struct{ middleware.TrustHosts }

// internalPaths are called by the panel's own containers at its Docker name, which is not
// a host it serves pages on. Each checks its caller, except the health check of the update
// helper (update.Swap), which tells nothing else. None builds a URL from the host.
var internalPaths = []string{proxy.AskPath, registry.EventsPath, "/api/agent-proxy/", "/api/health"}

// recoveryHosts reach the panel through an SSH tunnel when its own address does not answer
// (docs/recovery.md). A link built from one only leads back to the reader's own machine.
var recoveryHosts = []string{"localhost", "127.0.0.1", "::1"}

func (m panelHosts) Handle(r *web.Request, next web.Next) *web.Response {
	if slices.Contains(recoveryHosts, strings.ToLower(strings.Trim(r.Hostname(), "[]"))) {
		return next(r)
	}
	if slices.ContainsFunc(internalPaths, func(path string) bool {
		return r.URL.Path == path || strings.HasSuffix(path, "/") && strings.HasPrefix(r.URL.Path, path)
	}) {
		return next(r)
	}
	cfg := config.From(r)
	if cfg.App.Env != config.Local && cfg.App.Env != config.Testing {
		domain, ok, err := services.Store(r).GetSetting(r, store.SettingPanelDomain)
		if err == nil && ok && domain != "" && strings.EqualFold(r.Hostname(), domain) {
			return next(r)
		}
	}
	return m.TrustHosts.Handle(r, next)
}

type panelInertia struct{}

func (panelInertia) Handle(r *web.Request, next web.Next) *web.Response {
	// Without Web Crypto, Inertia cannot finish writing the history entry.
	return (inertia.Middleware{Share: share, ErrorPage: "Error", EncryptHistory: supportsHistoryEncryption(r)}).Handle(r, next)
}

func supportsHistoryEncryption(r *web.Request) bool {
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		return true
	}
	host := r.Host
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	return host == "localhost" || strings.HasSuffix(host, ".localhost") || net.ParseIP(strings.Trim(host, "[]")).IsLoopback()
}

func share(r *web.Request) (inertia.Props, error) {
	var sidebar any
	var queueProp any
	var updateState any

	if team := teams.FromContext(r); models.CurrentUser(r) != nil && team != nil {
		liveEvent := events.ResourceChanged{OrgID: team.ID}
		sidebar = inertia.Lazy(func(ctx context.Context) (any, error) {
			return sidebarProps(ctx)
		}).Live(liveEvent)
		queueProp = inertia.Lazy(func(ctx context.Context) (queue.SnapshotData, error) {
			return queue.Snapshot(ctx)
		}).Live(liveEvent)

		if updates.Visible(r) {
			state, err := updates.Current(r)
			if err != nil {
				return nil, err
			}
			updateState = state
		}
	}

	return inertia.Props{
		"name":    config.From(r).App.Name,
		"version": brand.Version,
		"status":  r.Session().Get("status"),
		"auth":    authProps(r),
		"sidebar": sidebar,
		"queue":   queueProp,
		"updates": updateState,
	}, nil
}

func sidebarProps(ctx context.Context) (any, error) {
	st := services.Store(ctx)
	projects, err := st.ListProjects(ctx)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(projects, func(a, b store.Project) int {
		return b.UpdatedAt.Compare(a.UpdatedAt)
	})
	summaries, err := st.ProjectSummaries(ctx)
	if err != nil {
		return nil, err
	}
	limit := min(len(projects), 5)
	recent := make([]inertia.Props, limit)
	for i := range limit {
		p := projects[i]
		recent[i] = inertia.Props{
			"id":           p.ID,
			"name":         p.Name,
			"app_count":    p.AppCount,
			"apps_running": summaries[p.ID].AppsRunning,
			"apps_stopped": summaries[p.ID].AppsStopped,
		}
	}

	dbs, err := st.ListDBInstances(ctx)
	if err != nil {
		return nil, err
	}
	failingDBs := 0
	for _, d := range dbs {
		if d.Error != "" {
			failingDBs++
		}
	}

	routes, err := st.AllRoutes(ctx)
	if err != nil {
		return nil, err
	}
	hosts := map[string]struct{}{}
	for _, rt := range routes {
		hosts[rt.Hostname] = struct{}{}
	}

	registries, err := st.ListRegistries(ctx)
	if err != nil {
		return nil, err
	}
	regSettings, err := st.GetRegistrySettings(ctx)
	if err != nil {
		return nil, err
	}
	registryCount := len(registries)
	if regSettings.Enabled {
		registryCount++
	}

	gitSources, err := st.ListGitConnections(ctx)
	if err != nil {
		return nil, err
	}

	objStore, err := st.GetObjectStoreSettings(ctx)
	if err != nil {
		return nil, err
	}
	storageState := "off"
	if objStore.Enabled {
		storageState = "running"
	}

	return inertia.Props{
		"projects_count":    len(projects),
		"recent_projects":   recent,
		"databases_count":   len(dbs),
		"databases_failing": failingDBs,
		"routes_count":      len(hosts),
		"registries_count":  registryCount,
		"git_sources_count": len(gitSources),
		"storage": inertia.Props{
			"enabled": objStore.Enabled,
			"state":   storageState,
		},
	}, nil
}

// authProps is the signed-in user as the pages see them: with their role in the team the
// request acts in, not the role stored on their row.
func authProps(r *web.Request) inertia.Props {
	user := models.CurrentUser(r)
	team := teams.FromContext(r)
	if user == nil || team == nil {
		return inertia.Props{"user": nil, "team": nil, "orgs": []any{}}
	}

	acting := *user
	acting.Role = team.Role
	orgs := make([]inertia.Props, len(team.Orgs))
	for i, o := range team.Orgs {
		orgs[i] = inertia.Props{"id": o.ID, "name": o.Name, "status": o.Status}
	}

	return inertia.Props{
		"server_owner": team.Role == models.Owner && (!services.From(r).MultiTenant || user.PlatformAdmin),
		"user":         acting,
		"team":         inertia.Props{"id": team.ID, "name": team.Name, "suspended": team.Suspended},
		"orgs":         orgs,
	}
}
