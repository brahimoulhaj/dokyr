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
	"app/handlers/apps"
	"app/internal/proxy"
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

type routeItem struct {
	URL         string `json:"url"`
	ID          string `json:"id"`
	Hostname    string `json:"hostname"`
	Path        string `json:"path"`
	AppID       string `json:"app_id"`
	AppName     string `json:"app_name"`
	ProjectID   string `json:"project_id"`
	StripPrefix bool   `json:"strip_prefix"`
	TLSMode     string `json:"tls_mode"`
	HostCount   int    `json:"host_count"`
}

func Index(r *web.Request) *web.Response {
	st := services.Store(r)
	all, err := st.AllRoutes(r)
	if err != nil {
		return web.Fail(err)
	}
	hosts := map[string]int{}
	modes := map[string]string{}
	routes := make([]routeItem, len(all))
	for i, rt := range all {
		hosts[rt.Hostname]++
		modes[rt.Hostname] = rt.TLSMode
		routes[i] = routeItem{
			URL: services.From(r).RoutePorts.URL(rt), ID: rt.ID, Hostname: rt.Hostname, Path: rt.Path,
			AppID: rt.AppID, AppName: rt.AppName, ProjectID: rt.ProjectID, StripPrefix: rt.StripPrefix, TLSMode: rt.TLSMode,
		}
	}
	for i := range routes {
		routes[i].HostCount = hosts[routes[i].Hostname]
	}

	projs, err := st.ListProjects(r)
	if err != nil {
		return web.Fail(err)
	}
	groups := make([]inertia.Props, 0, len(projs))
	for _, p := range projs {
		list, err := st.ListApps(r, p.ID)
		if err != nil {
			return web.Fail(err)
		}
		if len(list) == 0 {
			continue
		}
		options := make([]inertia.Props, len(list))
		for i, a := range list {
			options[i] = inertia.Props{"id": a.ID, "name": a.Name, "project_id": p.ID}
		}
		groups = append(groups, inertia.Props{"id": p.ID, "name": p.Name, "apps": options})
	}

	redirects, err := st.ListRedirects(r)
	if err != nil {
		return web.Fail(err)
	}
	redirectItems := make([]inertia.Props, len(redirects))
	for i, rd := range redirects {
		redirectItems[i] = inertia.Props{"id": rd.ID, "hostname": rd.Hostname, "target": rd.Target, "tls_mode": rd.TLSMode}
	}

	builtin := []inertia.Props{}
	if domain, _, err := st.GetSetting(r, store.SettingPanelDomain); err != nil {
		return web.Fail(err)
	} else if domain != "" {
		mode, _, _ := st.GetSetting(r, store.SettingPanelTLS)
		builtin = append(builtin, inertia.Props{"host": domain, "http_only": mode == store.TLSHTTPOnly, "kind": "panel", "to": "/settings"})
	}
	if reg, err := st.GetRegistrySettings(r); err != nil {
		return web.Fail(err)
	} else if reg.Enabled && reg.Domain != "" {
		builtin = append(builtin, inertia.Props{"host": reg.Domain, "http_only": reg.TLSMode == store.TLSHTTPOnly, "kind": "registry", "to": "/registry/builtin"})
	}
	if objects, err := st.GetObjectStoreSettings(r); err != nil {
		return web.Fail(err)
	} else if objects.Enabled && objects.Domain != "" {
		builtin = append(builtin, inertia.Props{"host": objects.Domain, "http_only": objects.TLSMode == store.TLSHTTPOnly, "kind": "storage", "to": "/storage"})
	}

	domains, err := st.ListMailDomains(r)
	if err != nil {
		return web.Fail(err)
	}
	names := map[string]string{}
	for _, d := range domains {
		names[d.Name] = d.ID
	}
	if cfg, err := st.GetMailServer(r); err != nil {
		return web.Fail(err)
	} else if cfg.Enabled && cfg.Hostname != "" {
		builtin = append(builtin, inertia.Props{"host": cfg.Hostname, "kind": "mailServer", "to": "/mail?tab=server"})
	}
	hostname := r.PathValue("hostname")
	if hostname != "" && proxy.ValidHost(strings.TrimPrefix(hostname, "*.")) != nil {
		return web.Abort(http.StatusNotFound)
	}
	return inertia.Render("Routing", inertia.Props{
		"hostname": hostname, "mailDomains": names, "tab": r.URL.Query().Get("tab"),
		"routes":    routes,
		"groups":    groups,
		"modes":     modes,
		"ports":     services.From(r).RoutePorts,
		"redirects": redirectItems,
		"builtin":   builtin,
	})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StoreInput]()
	if err != nil {
		return web.Fail(err)
	}

	host, path, fail := apps.ResolveRoute(r, nil, form.Hostname, form.Path, form.TLSMode)
	if fail != nil {
		return fail
	}
	st := services.Store(r)
	if err := st.InOrg(r, store.KindApp, form.AppID); errors.Is(err, store.ErrNotFound) {
		return web.Invalid("app_id", "app_id must be an existing app")
	} else if err != nil {
		return web.Fail(err)
	}
	rt, err := st.CreateRoute(r, store.RouteInput{
		Hostname:    host,
		Path:        path,
		AppID:       form.AppID,
		StripPrefix: form.StripPrefix && path != "/",
		TLSMode:     form.TLSMode,
	})
	if errors.Is(err, store.ErrConflict) {
		return web.Invalid("hostname", host+" already routes "+path)
	}
	if errors.Is(err, store.ErrNotFound) {
		return web.Invalid("app_id", "app_id must be an existing app")
	}
	if err != nil {
		return web.Fail(err)
	}
	if proxy := services.From(r).Proxy; proxy != nil {
		services.QueueProxy(r)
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

	return web.Redirect(apps.RoutingURL(r))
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

	return web.Redirect(apps.RoutingURL(r))
}

type RedirectInput struct {
	Hostname string `json:"hostname"`
	Target   string `json:"target"`
	TLSMode  string `json:"tls_mode"`
}

// plainHost is what was typed for a hostname, without scheme, path or trailing dot.
func plainHost(address string) string {
	host := strings.TrimSpace(address)
	if _, after, found := strings.Cut(host, "://"); found {
		host = after
	}
	host, _, _ = strings.Cut(host, "/")
	return strings.TrimSuffix(strings.ToLower(host), ".")
}

// StoreRedirect makes a hostname answer every request with a permanent redirect to another.
// The hostname must be free, and the target a plain hostname that is not itself a redirect,
// so a chain or a loop cannot be built.
func StoreRedirect(r *web.Request) *web.Response {
	in, err := r.Bind[RedirectInput]()
	if err != nil {
		return web.Fail(err)
	}
	if in.TLSMode != "" && !store.ValidTLSMode(in.TLSMode) {
		return web.Invalid("tls_mode", `tls_mode must be "auto" or "http_only"`)
	}
	host, target := plainHost(in.Hostname), plainHost(in.Target)
	if proxy.ValidHost(host) != nil || proxy.IsWildcard(host) {
		return web.Invalid("hostname", "hostname must be a name like www.example.com (no wildcard, no port)")
	}
	if proxy.ValidHost(target) != nil || proxy.IsWildcard(target) {
		return web.Invalid("target", "target must be a name like example.com (no wildcard, no port, no path)")
	}
	if host == target {
		return web.Invalid("target", "a hostname cannot redirect to itself")
	}
	if fail := apps.ReservedHost(r, host); fail != nil {
		return fail
	}
	st := services.Store(r)
	if taken, err := st.HostRouted(r, host); err != nil {
		return web.Fail(err)
	} else if taken {
		return web.Invalid("hostname", "this hostname already has routes or a redirect")
	}
	if _, err := st.HostRedirect(r, target); err == nil {
		return web.Invalid("target", "the target is itself a redirect")
	} else if !errors.Is(err, store.ErrNotFound) {
		return web.Fail(err)
	}
	rd, err := st.CreateRedirect(r, host, target, in.TLSMode)
	if errors.Is(err, store.ErrConflict) {
		return web.Invalid("hostname", "this hostname already has routes or a redirect")
	}
	if err != nil {
		return web.Fail(err)
	}
	applyProxy(r)
	record(r, "redirect.add", rd.ID, rd.Hostname, rd.Target)
	return web.Redirect(apps.RoutingURL(r))
}

func DestroyRedirect(r *web.Request) *web.Response {
	st := services.Store(r)
	rd, err := st.GetRedirect(r, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}
	if err := st.DeleteRedirect(r, rd.ID); err != nil {
		return web.Fail(err)
	}
	applyProxy(r)
	record(r, "redirect.remove", rd.ID, rd.Hostname, rd.Target)
	return web.Redirect(apps.RoutingURL(r))
}

func applyProxy(r *web.Request) {
	if proxy := services.From(r).Proxy; proxy != nil {
		services.QueueProxy(r)
	}
}

func record(r *web.Request, action, id, name, detail string) {
	user := models.CurrentUser(r)
	if err := services.Store(r).AddEvent(r, store.Event{
		UserID: user.ID, Actor: user.Email, Action: action, TargetType: "redirect", TargetID: id, TargetName: name, Detail: detail,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", action, "error", err)
	}
}
