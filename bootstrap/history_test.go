package bootstrap

import (
	"net/http/httptest"
	"testing"

	"go.laravel.com/web"
)

func TestHistoryEncryption(t *testing.T) {
	for _, tc := range []struct {
		url, proto string
		want       bool
	}{
		{"http://192.168.252.9/login", "http", false},
		{"http://panel.test/", "https", true},
		{"https://panel.test/", "", true},
		{"http://localhost:8080/", "", true},
		{"http://[::1]:8080/", "", true},
		{"http://127.0.0.1/", "", true},
		{"http://localhost.example.com/", "", false},
	} {
		r := httptest.NewRequest("GET", tc.url, nil)
		r.Header.Set("X-Forwarded-Proto", tc.proto)
		if supportsHistoryEncryption(&web.Request{Request: r}) != tc.want {
			t.Errorf("unexpected encryption for %s", tc.url)
		}
	}
}
