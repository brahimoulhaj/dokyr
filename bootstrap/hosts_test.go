package bootstrap

import (
	"net/http"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/services"
)

// The update helper asks for the health check at the panel's Docker name: refusing it would
// roll every update back. An SSH tunnel for recovery arrives as localhost.
func TestPanelHosts(t *testing.T) {
	ok := func(*web.Request) *web.Response { return web.Text("ok") }
	client := laraveltest.New(t, laravel.Options{
		Routes: laravel.Routes{API: func(route *routing.Router, _ *config.Config) {
			route.Get("/health", ok)
			route.Get("/page", ok)
		}},
		Middleware: Options().Middleware,
		Drivers:    Options().Drivers,
		Services: laravel.BuildServices(func(*config.Env, *laravel.App) services.Services {
			return services.Services{}
		}),
	}, laraveltest.Env(map[string]string{
		"APP_ENV": "production", "APP_URL": "http://203.0.113.10", "DATABASE_URL": "sqlite::memory:",
		"SESSION_DRIVER": "memory", "OTEL_SDK_DISABLED": "true",
	}))
	for url, want := range map[string]int{
		"http://dokyr:8080/api/health":           http.StatusOK,
		"http://203.0.113.10/api/page":           http.StatusOK,
		"http://localhost:8080/api/page":         http.StatusOK,
		"http://LOCALHOST:8080/api/page":         http.StatusOK,
		"http://127.0.0.1:8080/api/page":         http.StatusOK,
		"http://[::1]:8080/api/page":             http.StatusOK,
		"http://dokyr:8080/api/page":             http.StatusBadRequest,
		"http://203.0.113.9/api/page":            http.StatusBadRequest,
		"http://localhost.example.com/api/page":  http.StatusBadRequest,
		"http://127.0.0.1.example.com/api/page":  http.StatusBadRequest,
		"http://evil.localhost.example/api/page": http.StatusBadRequest,
	} {
		t.Run(url, func(t *testing.T) { client.Get(url).AssertStatus(want) })
	}
}
