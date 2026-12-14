package api

import (
	"panel/internal/powerdns"
	"path/filepath"
	"testing"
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
