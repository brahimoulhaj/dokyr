package apps

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"go.laravel.com/web"

	"app/internal/proxy"
	"app/internal/store"
	"app/services"
)

func projectRoute(r *web.Request) (store.Route, *web.Response) {
	st := services.Store(r)
	project := r.PathValue("id")
	if err := st.InOrg(r, store.KindProject, project); errors.Is(err, store.ErrNotFound) {
		return store.Route{}, web.Abort(http.StatusNotFound)
	} else if err != nil {
		return store.Route{}, web.Fail(err)
	}
	if r.PathValue("route") == "" {
		return store.Route{}, nil
	}
	rt, err := st.GetRoute(r, r.PathValue("route"))
	if errors.Is(err, store.ErrNotFound) || err == nil && rt.ProjectID != project {
		return rt, web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return rt, web.Fail(err)
	}
	return rt, nil
}

// RoutingURL returns only a validated local domain path after a route edit.
func RoutingURL(r *web.Request) string {
	if u, err := url.Parse(r.Referer()); err == nil && u.Host == r.Host {
		if host, ok := strings.CutPrefix(u.Path, "/domains/"); ok && proxy.ValidHost(strings.TrimPrefix(host, "*.")) == nil {
			path := "/domains/" + host
			if u.Query().Get("tab") == "redirects" {
				path += "?tab=redirects"
			}
			return path
		}
	}
	return "/domains"
}

func projectRoutingURL(r *web.Request) string {
	if r.URL.Query().Get("return") == "routing" {
		return RoutingURL(r)
	}
	return "/projects/" + r.PathValue("id") + "?tab=routing"
}

func SaveProjectRoute(r *web.Request) *web.Response {
	rt, fail := projectRoute(r)
	if fail != nil {
		return fail
	}
	in, err := r.Bind[routeInput]()
	if err != nil {
		return web.Fail(err)
	}
	st := services.Store(r)
	if err := st.InOrg(r, store.KindApp, in.AppID); errors.Is(err, store.ErrNotFound) {
		return web.Invalid("app_id", "app_id must be an existing app")
	} else if err != nil {
		return web.Fail(err)
	}
	app, err := st.GetApp(r, in.AppID)
	if err != nil {
		return web.Fail(err)
	}
	return writeRoute(r, app, rt.ID, projectRoutingURL(r), in)
}

func DeleteProjectRoute(r *web.Request) *web.Response {
	rt, fail := projectRoute(r)
	if fail != nil {
		return fail
	}
	app, err := services.Store(r).GetApp(r, rt.AppID)
	if err != nil {
		return web.Fail(err)
	}
	return removeRoute(r, app, rt.ID, projectRoutingURL(r))
}

func ProjectHost(r *web.Request) *web.Response {
	if _, fail := projectRoute(r); fail != nil {
		return fail
	}
	st := services.Store(r)
	host := r.PathValue("hostname")
	paths, err := st.HostRoutes(r, host)
	if err != nil {
		return web.Fail(err)
	}
	var appID string
	for _, rt := range paths {
		if rt.ProjectID == r.PathValue("id") {
			appID = rt.AppID
		}
	}
	if appID == "" {
		return web.Abort(http.StatusNotFound)
	}
	if fail := checkRouteHost(r, st, host); fail != nil {
		return fail
	}
	app, err := st.GetApp(r, appID)
	if err != nil {
		return web.Fail(err)
	}
	action := "host.delete"
	if r.Method == http.MethodDelete {
		err = st.DeleteHost(r, host)
	} else {
		in, bindErr := r.Bind[routeInput]()
		if bindErr != nil {
			return web.Fail(bindErr)
		}
		if !store.ValidTLSMode(in.TLSMode) {
			return web.Invalid("tls_mode", `tls_mode must be "auto" or "http_only"`)
		}
		action = "host.tls"
		err = st.SetHostTLS(r, host, in.TLSMode)
	}
	if err != nil {
		return web.Fail(err)
	}
	if proxy := services.From(r).Proxy; proxy != nil {
		services.QueueProxy(r)
	}
	notifyApp(r, action, app, host)
	return web.Redirect(projectRoutingURL(r))
}
