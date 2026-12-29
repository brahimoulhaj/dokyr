package api

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"panel/internal/dokploy"
	"panel/internal/executor"
	"panel/internal/store"
)

// Two things on one hostname conflict in the proxy, so the name of the mail server is
// refused everywhere, and the mail server is refused the names of the others.
func TestMailHostnameIsReserved(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	ctx := context.Background()
	const host = "mail.panel.test"
	pid := e.must(201, "POST", "/api/projects", map[string]any{"name": "p"})["id"].(string)
	app := e.must(201, "POST", "/api/projects/"+pid+"/apps", map[string]any{"name": "a", "image": "nginx:1", "port": 80})["id"].(string)
	set := func(ms store.MailServerSettings) {
		t.Helper()
		if err := e.srv.store.SetMailServer(ctx, ms); err != nil {
			t.Fatal(err)
		}
	}
	// Installed but turned off: the hostname cannot change, so it stays taken.
	for _, ms := range []store.MailServerSettings{{Enabled: true, Hostname: host}, {AdminUser: "admin", Hostname: host}} {
		set(ms)
		maintainer := e
		if ms.Enabled {
			maintainer = e.join("maint@example.test", "maintainer")
		}
		maintainer.must(409, "POST", "/api/routes", map[string]any{"hostname": host, "app_id": app})
		e.must(409, "POST", "/api/redirects", map[string]any{"hostname": host, "target": "example.com"})
		e.must(409, "PUT", "/api/settings/panel", map[string]any{"domain": host})
	}
	// Refused before the built-in service is asked for anything.
	e.srv.SetRegistry(struct{ BuiltinRegistry }{})
	e.srv.SetObjectStore(struct{ ObjectStore }{})
	fm, _ := newFakeMail(t)
	e.srv.SetMail(fm)
	conflict := func(path string, body map[string]any, want string) {
		t.Helper()
		if code, got := e.call("PUT", path, body); code != 409 || !strings.Contains(fmt.Sprint(got), want) {
			t.Errorf("%s %v = %d %v", path, body, code, got)
		}
	}
	conflict("/api/registry/settings", map[string]any{"enabled": true, "domain": host}, "the mail server uses this domain")
	conflict("/api/object-store", map[string]any{"enabled": true, "domain": host}, "the mail server uses this domain")
	set(store.MailServerSettings{})
	if err := e.srv.store.SetRegistrySettings(ctx, store.RegistrySettings{Enabled: true, Domain: "registry.panel.test"}); err != nil {
		t.Fatal(err)
	}
	if err := e.srv.store.SetObjectStoreSettings(ctx, store.ObjectStoreSettings{Enabled: true, Domain: "s3.panel.test"}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"registry.panel.test", "s3.panel.test"} {
		conflict("/api/mail/server", map[string]any{"enabled": true, "hostname": name}, "already used by the panel or an app")
	}
	e.must(201, "POST", "/api/routes", map[string]any{"hostname": host, "app_id": app})
}

func TestDokployRedirectReservedHosts(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	ctx := context.Background()
	if err := e.srv.store.SetSetting(ctx, store.SettingPanelDomain, "panel.panel.test"); err != nil {
		t.Fatal(err)
	}
	if err := e.srv.store.SetMailServer(ctx, store.MailServerSettings{Enabled: true, Hostname: "mail.panel.test"}); err != nil {
		t.Fatal(err)
	}
	u, err := e.srv.store.ListUsers(ctx)
	if err != nil || len(u) == 0 {
		t.Fatal(u, err)
	}
	r := httptest.NewRequest("POST", "/", nil)
	r = r.WithContext(context.WithValue(store.WithOrg(ctx, store.DefaultOrgID), userKey, u[0]))
	for host, want := range map[string]string{
		"panel.panel.test": "the panel itself uses this domain",
		"mail.panel.test":  "the mail server uses this domain",
	} {
		if status, msg := e.srv.dokployRedirect(r, dokploy.HostRedirect{Hostname: host, Target: "example.com"}); status != "skipped" || msg != want {
			t.Errorf("%s: %q %q", host, status, msg)
		}
	}
	if status, msg := e.srv.dokployRedirect(r, dokploy.HostRedirect{Hostname: "www.panel.test", Target: "example.com"}); status != "created" {
		t.Errorf("free hostname: %q %q", status, msg)
	}
}

type downSwarm struct{ testSwarm }

func (*downSwarm) SwarmError() error { return errors.New("Swarm is unavailable: two managers") }
func (*downSwarm) SwarmNodes(context.Context) ([]executor.SwarmNode, error) {
	return nil, errors.New("not a manager")
}

func (*downSwarm) SwarmRepair() error { return errors.New("pending") }

type repairingSwarm struct{ testSwarm }

func (*repairingSwarm) SwarmRepair() error { return errors.New("web: no route") }

func TestNodesWhileSwarmIsDown(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	e.srv.SetSwarm(&downSwarm{}, 1)
	got := e.must(200, "GET", "/api/docker/nodes", nil)
	if got["degraded"] != "Swarm is unavailable: two managers" || got["mode"] != "swarm" || got["enabled"] != true || len(got["nodes"].([]any)) != 0 {
		t.Fatal(got)
	}
	if got["repairing"] != "" {
		t.Error("two warnings for one outage")
	}
	e.srv.SetSwarm(&repairingSwarm{}, 1)
	if got := e.must(200, "GET", "/api/docker/nodes", nil); got["degraded"] != "" || got["repairing"] != "web: no route" {
		t.Error(got)
	}
	e.srv.SetSwarm(&testSwarm{}, 1)
	if got := e.must(200, "GET", "/api/docker/nodes", nil); got["degraded"] != "" || got["repairing"] != "" {
		t.Fatal(got)
	}
}
