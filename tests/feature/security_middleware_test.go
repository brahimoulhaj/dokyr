package feature_test

import (
	"testing"

	"app/tests"
)

func TestSecurityHeadersOnWebAndAPI(t *testing.T) {
	client := tests.New(t)

	// Plain HTTP API response sets nosniff, DENY, same-origin, strict API CSP, and no HSTS.
	apiRes := client.GetJSON("/api/meta").AssertOK()
	if got := apiRes.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q", got)
	}
	if got := apiRes.Header.Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("X-Frame-Options = %q", got)
	}
	if got := apiRes.Header.Get("Referrer-Policy"); got != "same-origin" {
		t.Fatalf("Referrer-Policy = %q", got)
	}
	if got := apiRes.Header.Get("Content-Security-Policy"); got != "default-src 'none'; frame-ancestors 'none'" {
		t.Fatalf("Content-Security-Policy = %q", got)
	}
	if got := apiRes.Header.Get("Strict-Transport-Security"); got != "" {
		t.Fatalf("expected no HSTS over plain HTTP, got %q", got)
	}

	// HTTPS via trusted loopback proxy adds HSTS.
	httpsRes := client.WithIP("127.0.0.1").
		WithHeader("X-Forwarded-Proto", "https").
		GetJSON("/api/meta").
		AssertOK()
	if got := httpsRes.Header.Get("Strict-Transport-Security"); got != "max-age=15552000" {
		t.Fatalf("Strict-Transport-Security = %q", got)
	}

	// Web pages get security headers without the API-only default-src 'none' CSP.
	webRes := client.Get("/login").AssertOK()
	if got := webRes.Header.Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("web X-Frame-Options = %q", got)
	}
	if got := webRes.Header.Get("Content-Security-Policy"); got != "" {
		t.Fatalf("expected no API CSP on web page, got %q", got)
	}
}
