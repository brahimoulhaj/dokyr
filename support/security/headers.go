package security

import (
	"net/http"
	"net/url"
	"strings"

	"app/internal/proxy"
	"app/services"

	"go.laravel.com/web"
)

// Headers applies Dokyr's security response headers, matching internal/api/middleware.go:
// nosniff, DENY framing, same-origin referrer, HSTS over HTTPS only, and a strict
// non-document CSP on JSON /api/ responses (excluding proxied Adminer pages).
type Headers struct{}

func (Headers) Handle(r *web.Request, next web.Next) *web.Response {
	viaHTTPS := r.Header.Get(proxy.PanelSchemeHeader) == "https" && services.From(r).Proxy.Authenticates(r.Header.Get(proxy.PanelTokenHeader))
	r.Header.Del(proxy.PanelTokenHeader)
	r.Header.Del(proxy.PanelSchemeHeader)
	if viaHTTPS {
		r.Header.Set("X-Forwarded-Proto", "https")
	}
	res := next(r)
	if viaHTTPS {
		// Named routes are resolved lazily. Keep redirects on the outside origin
		// without trusting the other containers on Caddy's Docker network.
		secureRedirects(res.Header, r.Host)
	}
	res.WithHeader("X-Content-Type-Options", "nosniff")
	res.WithHeader("X-Frame-Options", "DENY")
	res.WithHeader("Referrer-Policy", "same-origin")

	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		res.WithHeader("Strict-Transport-Security", "max-age=15552000")
	}
	if strings.HasPrefix(r.URL.Path, "/api/") && !strings.Contains(r.URL.Path, "/adminer/") {
		res.WithHeader("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	}

	return res
}

func secureRedirects(headers http.Header, host string) {
	for _, name := range []string{"Location", "X-Inertia-Location", "X-Inertia-Redirect"} {
		raw := headers.Get(name)
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err == nil && u.Scheme == "http" && u.User == nil && strings.EqualFold(u.Host, host) {
			u.Scheme = "https"
			headers.Set(name, u.String())
		}
	}
}
