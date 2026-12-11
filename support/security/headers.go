package security

import (
	"strings"

	"go.laravel.com/web"
)

// Headers applies Dokyr's security response headers, matching internal/api/middleware.go:
// nosniff, DENY framing, same-origin referrer, HSTS over HTTPS only, and a strict
// non-document CSP on JSON /api/ responses (excluding proxied Adminer pages).
type Headers struct{}

func (Headers) Handle(r *web.Request, next web.Next) *web.Response {
	res := next(r)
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
