package routesview

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"go.laravel.com/event"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/events"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/teams"
)

type StoreInput struct {
	Hostname    string `json:"hostname"`
	Path        string `json:"path"`
	AppID       string `json:"app_id"`
	StripPrefix bool   `json:"strip_prefix"`
	TLSMode     string `json:"tls_mode"`
}

func (f *StoreInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Hostname, rule.Required, rule.Max(253)),
		rule.Field(&f.AppID, rule.Required),
	)
}

func Index(r *web.Request) *web.Response {
	st := services.Store(r)
	rawRoutes, err := st.AllRoutes(r)
	if err != nil {
		return web.Fail(err)
	}
	routes := make([]inertia.Props, len(rawRoutes))
	for i, rt := range rawRoutes {
		routes[i] = inertia.Props{
			"id":           rt.ID,
			"hostname":     rt.Hostname,
			"path":         rt.Path,
			"app_id":       rt.AppID,
			"app_name":     rt.AppName,
			"project_id":   rt.ProjectID,
			"project_name": rt.ProjectName,
			"strip_prefix": rt.StripPrefix,
			"tls_mode":     rt.TLSMode,
		}
	}

	redirects, err := st.ListRedirects(r)
	if err != nil {
		return web.Fail(err)
	}

	projs, err := st.ListProjects(r)
	if err != nil {
		return web.Fail(err)
	}
	apps := make([]inertia.Props, 0)
	for _, p := range projs {
		list, err := st.ListApps(r, p.ID)
		if err != nil {
			return web.Fail(err)
		}
		for _, a := range list {
			apps = append(apps, inertia.Props{
				"id":           a.ID,
				"name":         a.Name,
				"project_id":   p.ID,
				"project_name": p.Name,
			})
		}
	}

	return inertia.Render("Routing", inertia.Props{
		"routes":    routes,
		"redirects": redirects,
		"apps":      apps,
	})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StoreInput]()
	if err != nil {
		return web.Fail(err)
	}

	path := strings.TrimSpace(form.Path)
	if path == "" {
		path = "/"
	}
	st := services.Store(r)
	rt, err := st.CreateRoute(r, store.RouteInput{
		Hostname:    strings.ToLower(strings.TrimSpace(form.Hostname)),
		Path:        path,
		AppID:       form.AppID,
		StripPrefix: form.StripPrefix,
		TLSMode:     form.TLSMode,
	})
	if errors.Is(err, store.ErrConflict) {
		return web.Invalid("hostname", "a route for this hostname and path already exists")
	}
	if errors.Is(err, store.ErrNotFound) {
		return web.Invalid("app_id", "app not found")
	}
	if err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	if err := st.AddEvent(r, store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     "domain.add",
		TargetType: "route",
		TargetID:   rt.ID,
		TargetName: rt.Hostname,
		Detail:     rt.Path,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "domain.add", "error", err)
	}

	if team := teams.FromContext(r); team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{
			OrgID:    team.ID,
			Resource: "routes",
			ID:       rt.ID,
		})
	}

	return web.RedirectRoute("routing.index")
}

func Destroy(r *web.Request) *web.Response {
	id := r.PathValue("id")
	st := services.Store(r)
	rt, err := st.GetRoute(r, id)
	if errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	if err := st.DeleteRoute(r, rt.ID); err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	if err := st.AddEvent(r, store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     "domain.remove",
		TargetType: "route",
		TargetID:   rt.ID,
		TargetName: rt.Hostname,
		Detail:     rt.Path,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "domain.remove", "error", err)
	}

	if team := teams.FromContext(r); team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{
			OrgID:    team.ID,
			Resource: "routes",
			ID:       rt.ID,
		})
	}

	return web.RedirectRoute("routing.index")
}
