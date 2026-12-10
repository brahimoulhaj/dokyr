package bootstrap

import (
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/commands"
	"app/database/migrations"
	"app/database/schema"
	"app/database/seeders"
	"app/handlers/setup"
	"app/internal/brand"
	"app/jobs"
	"app/listeners"
	"app/models"
	"app/resources"
	"app/routes"
	"app/services"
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

			m.Web.Append(auth.Session[models.User]{})
			m.Web.Append(setup.RequireOwner{})
			m.Web.Append(teams.Resolve{})

			m.Web.Append(inertia.Middleware{
				Share:          share,
				ErrorPage:      "Error",
				EncryptHistory: true,
			})
		},
		Views: resources.Views,

		Drivers:    []db.Driver{sqlite.Driver},
		Migrations: migrations.All,
		Schema:     schema.Dumps,
		Seeders:    seeders.All,

		Commands:  commands.All,
		Schedule:  commands.Schedule,
		Listeners: listeners.All,
		Jobs:      jobs.All,

		Services: laravel.BuildServices(services.New),
	}
}

func share(r *web.Request) (inertia.Props, error) {
	return inertia.Props{
		"name":    config.From(r).App.Name,
		"version": brand.Version,
		"status":  r.Session().Get("status"),
		"auth":    authProps(r),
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
		"user": acting,
		"team": inertia.Props{"id": team.ID, "name": team.Name, "suspended": team.Suspended},
		"orgs": orgs,
	}
}
