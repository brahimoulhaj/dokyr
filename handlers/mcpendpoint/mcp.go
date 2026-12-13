package mcpendpoint

import (
	"net/http"

	"go.laravel.com/web"

	"app/internal/brand"
	"app/internal/store"
	"app/services"
)

func Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		svc := services.From(r.Context())
		handler := svc.MCP
		if handler == nil {
			// Feature tests use a transaction scoped to this request.
			handler = svc.MCPHandler(services.Store(r.Context()), "", store.BuildLimits{})
		}
		handler.ServeHTTP(w, r)
	})
}

func Info(r *web.Request) *web.Response {
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	base := scheme + "://" + r.Host
	return web.JSON(map[string]any{
		"endpoint": base + "/mcp",
		"version":  brand.Version,
	})
}
