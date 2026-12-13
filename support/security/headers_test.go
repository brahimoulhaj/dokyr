package security

import (
	"net/http"
	"testing"
)

func TestCaddyRedirects(t *testing.T) {
	for _, name := range []string{"Location", "X-Inertia-Location", "X-Inertia-Redirect"} {
		for input, want := range map[string]string{
			"http://panel.test/login":          "https://panel.test/login",
			"http://panel.test/?tab=a%2Fb#top": "https://panel.test/?tab=a%2Fb#top",
			"/login":                           "/login",
			"http://panel.test.other/":         "http://panel.test.other/",
			"http://panel.test:8090/":          "http://panel.test:8090/",
			"https://panel.test/":              "https://panel.test/",
		} {
			h := make(http.Header)
			h.Set(name, input)
			secureRedirects(h, "panel.test")
			if got := h.Get(name); got != want {
				t.Errorf("%s got %s, want %s", name, got, want)
			}
		}
	}
}
