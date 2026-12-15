package api

import (
	"context"
	"path/filepath"
	"testing"

	"panel/internal/mail"
	"panel/internal/powerdns"
	"panel/internal/store"
)

func TestPowerDNSOptIn(t *testing.T) {
	e := newEnv(t)
	e.srv.SetPowerDNS(powerdns.New(e.ex, "test-dns", filepath.Join(t.TempDir(), "key")))
	const path = "/api/platform/dns"
	e.must(401, "GET", path, nil)
	e.signIn()
	e.must(404, "GET", path+"/logs?operation=old", nil)
	if lines := e.list(path + "/logs"); len(lines) != 0 {
		t.Fatal(lines)
	}
	admin := e.join("admin@example.test", "admin")
	admin.must(403, "GET", path+"/logs", nil)
	admin.must(403, "GET", path+"/logs?operation=old", nil)
	admin.must(403, "GET", path, nil)
	ns := map[string]any{"nameservers": []string{"NS.Provider.test."}}
	admin.must(403, "PUT", path+"/nameservers", ns)
	e.must(200, "PUT", path+"/nameservers", ns)
	e.must(422, "PUT", path+"/nameservers", map[string]any{"nameservers": []string{"ns.test", "NS.test."}})
	if st := e.must(200, "GET", path, nil); st["nameservers"].([]any)[0] != "ns.provider.test" {
		t.Fatal(st)
	}
	e.srv.serverAddrs = func() []string { return []string{"192.0.2.1"} }
	if st := e.must(200, "GET", path, nil); st["enabled"] != false || st["server_addresses"].([]any)[0] != "192.0.2.1" {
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

func TestAutoPublishRequiresBothSelectors(t *testing.T) {
	records := mail.ParseZone("a._domainkey.shop.test. IN TXT \"v=DKIM1; p=A\"\nb._domainkey.shop.test. IN TXT \"v=DKIM1; p=B\"")
	if len(records) != 2 || !hasDKIMKeys("shop.test", records) || hasDKIMKeys("other.test", records) || hasDKIMKeys("shop.test", records[:1]) || hasDKIMKeys("shop.test", []mail.Record{records[0], records[0]}) {
		t.Fatal(records)
	}
}
