package services

import (
	"app/internal/store"
	"testing"
)

func TestRoutePorts(t *testing.T) {
	local := RoutePorts{HTTP: 8881, HTTPS: 8444}
	standard := RoutePorts{HTTP: 80, HTTPS: 443}
	for _, tc := range []struct {
		ports            RoutePorts
		mode, path, want string
	}{
		{local, store.TLSHTTPOnly, "/", "http://wp.localhost:8881"},
		{local, store.TLSAuto, "/api", "https://wp.localhost:8444/api"},
		{standard, store.TLSAuto, "/", "https://wp.localhost"},
		{standard, store.TLSHTTPOnly, "/api", "http://wp.localhost/api"},
	} {
		route := store.Route{Hostname: "wp.localhost", Path: tc.path, TLSMode: tc.mode}
		if got := tc.ports.URL(route); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}
