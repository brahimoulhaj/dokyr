package routesview

import (
	"net/http"
	"strings"

	"go.laravel.com/web"

	"app/internal/proxy"
	"app/services"
)

// CertificatePermission answers Caddy before it issues a certificate for a
// single tenant hostname. The wildcard route must still serve HTTPS.
func CertificatePermission(r *web.Request) *web.Response {
	name := strings.ToLower(strings.TrimSuffix(r.URL.Query().Get("domain"), "."))
	_, parent, _ := strings.Cut(name, ".")
	if parent == "" || proxy.ValidHost(name) != nil {
		return web.Abort(http.StatusForbidden)
	}
	allowed, err := services.Store(r).WildcardServesTLS(r, parent)
	if err != nil {
		return web.Fail(err)
	}
	if !allowed {
		return web.Abort(http.StatusForbidden)
	}
	return web.Text("")
}
