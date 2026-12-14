package api

import (
	"context"
	"path/filepath"
	"testing"

	"panel/internal/powerdns"
	"panel/internal/store"
)

func TestPowerDNSOptIn(t *testing.T) {
	e := newEnv(t)
	e.srv.SetPowerDNS(powerdns.New(e.ex, "test-dns", filepath.Join(t.TempDir(), "key")))
	const path = "/api/platform/dns"
	e.must(401, "GET", path, nil)
	e.signIn()
	if st := e.must(200, "GET", path, nil); st["enabled"] != false {
		t.Fatal(st)
	}
	e.must(409, "GET", path+"/zones", nil)
	e.must(409, "POST", path+"/zones?name=example.org", map[string]any{"ip": "192.0.2.1"})
	if len(e.ex.Specs) != 0 {
		t.Fatal("unexpected container")
	}
}

func TestAutoPublishRequiresOwnerSession(t *testing.T) {
	for _, tc := range []struct {
		role                     string
		platform, token, allowed bool
	}{
		{"owner", true, false, true}, {"owner", true, true, false}, {"owner", false, false, false}, {"admin", true, false, false}, {"admin", false, false, false},
	} {
		ctx := context.WithValue(t.Context(), userKey, store.User{Role: tc.role, PlatformAdmin: tc.platform})
		if tc.token {
			ctx = context.WithValue(ctx, tokenKey, &store.APIToken{})
		}
		if canPublishMail(ctx) != tc.allowed {
			t.Errorf("wrong DNS access for %+v", tc)
		}
	}
}
