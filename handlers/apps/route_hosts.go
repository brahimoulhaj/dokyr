package apps

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.laravel.com/web"

	"app/internal/proxy"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/teams"
)

// ResolveRoute normalizes what was typed for a route (an address like
// "https://Shop.example.com/api/" is accepted) and refuses a hostname that cannot be
// routed. current is the route being changed, if any; its own hostname is not checked
// again. The failure is the response to return.
func ResolveRoute(r *web.Request, current *store.Route, hostname, path, tlsMode string) (host, normalized string, fail *web.Response) {
	if tlsMode != "" && !store.ValidTLSMode(tlsMode) {
		return "", "", web.Invalid("tls_mode", `tls_mode must be "auto" or "http_only"`)
	}
	host = strings.TrimSpace(hostname)
	if _, after, found := strings.Cut(host, "://"); found {
		host = after
	}
	host, suffix, hasPath := strings.Cut(host, "/")
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if strings.TrimSpace(path) == "" && hasPath {
		path = "/" + suffix
	}
	if err := proxy.ValidSiteHost(host); err != nil {
		return "", "", web.Invalid("hostname", "hostname must be a name like shop.example.com, or *.example.com for every other name under example.com (no port)")
	}
	if current == nil || current.Hostname != host {
		if fail := checkRouteHost(r, services.Store(r), host); fail != nil {
			return "", "", fail
		}
	}
	normalized, ok := store.NormalizePath(path)
	if !ok {
		return "", "", web.Invalid("path", "path must be / or a prefix like /api (letters, digits, - . _ ~ between slashes)")
	}
	return host, normalized, nil
}

// ReservedHost refuses a hostname the panel or a built-in service already answers on.
func ReservedHost(r *web.Request, host string) *web.Response {
	return checkRouteHost(r, services.Store(r), host)
}

func checkRouteHost(r *web.Request, st *store.Store, host string) *web.Response {
	panel, _, err := st.GetSetting(r, store.SettingPanelDomain)
	if err != nil {
		return web.Fail(err)
	}
	registry, err := st.GetRegistrySettings(r)
	if err != nil {
		return web.Fail(err)
	}
	objects, err := st.GetObjectStoreSettings(r)
	if err != nil {
		return web.Fail(err)
	}
	mailHost, err := st.MailHost(r)
	if err != nil {
		return web.Fail(err)
	}
	switch {
	case host == panel:
		return web.Invalid("hostname", "this hostname is the panel's own domain")
	case mailHost != "" && host == mailHost:
		return web.Invalid("hostname", "this hostname is the mail server's domain")
	case registry.Enabled && host == registry.Domain:
		return web.Invalid("hostname", "this hostname is the built-in registry's domain")
	case objects.Domain != "" && host == objects.Domain:
		return web.Invalid("hostname", "this hostname is the built-in storage's domain")
	}
	if _, err := st.HostRedirect(r, host); err == nil {
		return web.Invalid("hostname", "this hostname redirects to another; remove the redirect first")
	} else if !errors.Is(err, store.ErrNotFound) {
		return web.Fail(err)
	}
	routes, err := st.HostRoutes(r, host)
	if err != nil {
		return web.Fail(err)
	}
	for _, route := range routes {
		if err := st.InOrg(r, store.KindRoute, route.ID); errors.Is(err, store.ErrNotFound) {
			return web.Invalid("hostname", "this hostname is already in use")
		} else if err != nil {
			return web.Fail(err)
		}
	}
	if team := teams.FromContext(r); team != nil && team.Role != models.Owner && team.Role != models.Admin {
		raw, found, err := st.GetSetting(r, store.SettingPanelRetired)
		if err != nil {
			return web.Fail(err)
		}
		if found && raw != "" {
			var retired []string
			if err := json.Unmarshal([]byte(raw), &retired); err != nil {
				return web.Fail(err)
			}
			wildcard := proxy.IsWildcard(host)
			domain := strings.TrimPrefix(host, "*.")
			for _, name := range retired {
				if name == host && !wildcard {
					return web.Invalid("hostname", name+" used to be the panel's own domain; ask an admin to add it")
				}
				if wildcard && strings.HasSuffix(name, "."+domain) {
					return web.Invalid("hostname", name+" used to be the panel's own domain; ask an admin to add this wildcard route")
				}
			}
		}
	}
	return nil
}

func RouteDNS(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	hostname := r.PathValue("hostname")
	routes, err := services.Store(r).AppRoutes(r, app.ID)
	if err != nil {
		return web.Fail(err)
	}
	index := slices.IndexFunc(routes, func(route store.Route) bool { return route.Hostname == hostname })
	if index < 0 {
		return web.Abort(http.StatusNotFound)
	}
	lookup := hostname
	if strings.HasPrefix(hostname, "*.") {
		lookup = "wildcard-check." + hostname[2:]
	}
	ctx, cancel := context.WithTimeout(r, 4*time.Second)
	defer cancel()
	addresses, err := net.DefaultResolver.LookupHost(ctx, lookup+".")
	if err != nil {
		if dns, ok := errors.AsType[*net.DNSError](err); !ok || !dns.IsNotFound {
			return web.Abort(http.StatusServiceUnavailable)
		}
	}
	if addresses == nil {
		addresses = []string{}
	}
	server := publicAddrs()
	cdn := cdnOf(addresses)
	var pointsHere *bool
	if len(server) > 0 {
		match := slices.ContainsFunc(addresses, func(addr string) bool { return slices.Contains(server, addr) })
		if match || (cdn == "" && routes[index].TLSMode != store.TLSHTTPOnly) {
			pointsHere = &match
		}
	}
	return web.JSON(map[string]any{
		"hostname": hostname, "addresses": addresses, "resolves": len(addresses) != 0,
		"server_addresses": server, "points_here": pointsHere, "cdn": cdn,
	}).WithHeader("Cache-Control", "no-store")
}
