package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"panel/internal/hostmetrics"
	"panel/internal/store"
)

// inOrg is the same browser acting in another organisation.
func (e *env) inOrg(org string) *env {
	c := *e
	c.org = org
	return &c
}

// TestEveryRouteIsScoped: every path wildcard of every route says what it names, so the
// organisation check covers it (scope.go), and no rule is left over from a route that
// is gone.
func TestEveryRouteIsScoped(t *testing.T) {
	src, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatal(err)
	}
	used := map[string]bool{}
	routes := regexp.MustCompile(`mux\.Handle(?:Func)?\("([^"]+)"`).FindAllStringSubmatch(string(src), -1)
	if len(routes) < 100 {
		t.Fatalf("found %d routes in server.go: the pattern no longer matches how routes are registered", len(routes))
	}
	for _, m := range routes {
		path := patternPath(m[1])
		if !strings.HasPrefix(path, "/api/") || platformPath(path) {
			continue
		}
		for _, name := range wildcards(path) {
			rule, ok := ruleFor(path, name)
			if !ok {
				t.Errorf("%s: no scope rule for {%s}: add one to scopeRules", m[1], name)
				continue
			}
			used[rule.prefix+" "+rule.wildcard] = true
		}
	}
	for _, rule := range scopeRules {
		if !used[rule.prefix+" "+rule.wildcard] {
			t.Errorf("scope rule %s {%s} matches no route", rule.prefix, rule.wildcard)
		}
	}
}

// TestOrganizationsAreIsolated: a member of one organisation finds nothing of another's,
// by ID in the path, by ID in a body, in lists or through a token; and on a multi-tenant
// panel cannot reach the server's own settings.
func TestOrganizationsAreIsolated(t *testing.T) {
	e := newEnv(t)
	e.srv.authRate.max = 1000
	e.signIn() // a@b.co: owner of the default organisation, platform admin
	ctx := context.Background()
	st := e.srv.store

	// Organisation A (the default one) and what it owns.
	pA := e.must(201, "POST", "/api/projects", map[string]any{"name": "Alpha"})["id"].(string)
	aA := e.must(201, "POST", "/api/projects/"+pA+"/apps", map[string]any{"name": "web", "image": "nginx:1", "port": 80})["id"].(string)
	rA := e.must(201, "POST", "/api/routes", map[string]any{"hostname": "alpha.example.com", "app_id": aA})["id"].(string)
	xA := e.must(201, "POST", "/api/redirects", map[string]any{"hostname": "www.alpha.example.com", "target": "alpha.example.com"})["id"].(string)
	dA := e.must(202, "POST", "/api/apps/"+aA+"/deploy", nil)["id"].(string)
	tokA := e.must(201, "POST", "/api/tokens", map[string]any{"name": "ci"})["id"].(string)
	invA := e.must(201, "POST", "/api/invites", map[string]any{"email": "later@b.co", "role": "admin"})["id"].(string)
	adamID := e.join("adam@b.co", "maintainer").must(200, "GET", "/api/auth/me", nil)["id"].(string) // in A only
	reg, err := st.CreateRegistry(ctx, "ghcr", store.RegistryCredentials{Server: "ghcr.io", Username: "a", Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	git, err := st.CreateGitConnection(ctx, "gitlab", "src", "https://gitlab.com", "secret")
	if err != nil {
		t.Fatal(err)
	}
	s3, err := st.CreateS3Connection(ctx, store.S3Input{S3Connection: store.S3Connection{Name: "s3", Endpoint: "s3.example.com", Bucket: "b"}, SecretKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := st.CreateNotificationChannel(ctx, "ops", "webhook", map[string]string{"url": "https://example.com/hook"})
	if err != nil {
		t.Fatal(err)
	}
	rule, err := st.CreateAlertRule(ctx, store.AlertRule{Event: "app.crashed", ChannelID: ch.ID, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}

	// Organisation B, with an admin who belongs to it alone.
	orgB := e.must(201, "POST", "/api/orgs", map[string]any{"name": "Beta Corp"})
	if orgB["slug"] != "beta-corp" || orgB["role"] != "owner" {
		t.Fatalf("org = %v", orgB)
	}
	b := e.inOrg(orgB["id"].(string)).join("bob@b.co", "admin")
	if me := b.must(200, "GET", "/api/auth/me", nil); me["role"] != "admin" || me["org"].(map[string]any)["id"] != orgB["id"] ||
		len(me["orgs"].([]any)) != 1 || me["platform_admin"] != false {
		t.Fatalf("bob = %v", me)
	}
	pB := b.must(201, "POST", "/api/projects", map[string]any{"name": "Beta"})["id"].(string)
	aB := b.must(201, "POST", "/api/projects/"+pB+"/apps", map[string]any{"name": "web", "image": "nginx:1", "port": 80})["id"].(string)

	// Every route naming one of A's resources answers B as if it did not exist.
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"GET", "/api/projects/" + pA, nil},
		{"PATCH", "/api/projects/" + pA, map[string]any{"name": "Mine"}},
		{"GET", "/api/projects/" + pA + "/environment", nil},
		{"POST", "/api/projects/" + pA + "/apps", map[string]any{"name": "x", "image": "nginx:1", "port": 80}},
		{"DELETE", "/api/projects/" + pA, nil},
		{"GET", "/api/apps/" + aA, nil},
		{"PATCH", "/api/apps/" + aA, map[string]any{"image": "evil:1"}},
		{"POST", "/api/apps/" + aA + "/deploy", nil},
		{"POST", "/api/apps/" + aA + "/stop", nil},
		{"GET", "/api/apps/" + aA + "/deployments", nil},
		{"GET", "/api/apps/" + aA + "/logs/stream", nil},
		{"GET", "/api/apps/" + aA + "/routes", nil},
		{"DELETE", "/api/apps/" + aA, nil},
		{"GET", "/api/deployments/" + dA, nil},
		{"GET", "/api/deployments/" + dA + "/log", nil},
		{"POST", "/api/deployments/" + dA + "/rollback", nil},
		{"PATCH", "/api/routes/" + rA, map[string]any{"hostname": "alpha.example.com", "app_id": aB}},
		{"DELETE", "/api/routes/" + rA, nil},
		{"DELETE", "/api/redirects/" + xA, nil},
		{"PATCH", "/api/hosts/alpha.example.com", map[string]any{"tls_mode": "http_only"}},
		{"DELETE", "/api/registries/" + reg.ID, nil},
		{"GET", "/api/git-sources/" + git.ID + "/repos", nil},
		{"DELETE", "/api/s3-connections/" + s3.ID, nil},
		{"PUT", "/api/notification-channels/" + ch.ID, map[string]any{"name": "mine"}},
		{"DELETE", "/api/alert-rules/" + rule.ID, nil},
		{"DELETE", "/api/tokens/" + tokA, nil},
		{"DELETE", "/api/invites/" + invA, nil},
		{"PATCH", "/api/users/" + adamID, map[string]any{"role": "admin"}},
		{"DELETE", "/api/users/" + adamID, nil},
	} {
		if code, m := b.call(c.method, c.path, c.body); code != 404 {
			t.Errorf("B: %s %s = %d %v, want 404", c.method, c.path, code, m)
		}
	}

	// Nor by naming them in a body, whatever the case of the field.
	for _, c := range []struct {
		path string
		body map[string]any
	}{
		{"/api/routes", map[string]any{"hostname": "beta.example.com", "app_id": aA}},
		{"/api/routes", map[string]any{"hostname": "beta.example.com", "App_ID": aA}},
		{"/api/projects/" + pB + "/apps", map[string]any{"name": "x", "image": "nginx:1", "port": 80, "registry_id": reg.ID}},
		{"/api/alert-rules", map[string]any{"event": "app.crashed", "channel_id": ch.ID}},
		{"/api/alert-rules", map[string]any{"event": "app.crashed", "target_id": aA, "channel_id": "x"}},
	} {
		if code, m := b.call("POST", c.path, c.body); code != 422 || errCode(m) != "not_found" {
			t.Errorf("B: POST %s %v = %d %v, want 422 not_found", c.path, c.body, code, m)
		}
	}
	// A hostname A routes cannot get a path of B's, however it is written.
	for _, host := range []string{"alpha.example.com", "https://Alpha.Example.com/admin", "alpha.example.com."} {
		if code, m := b.call("POST", "/api/routes", map[string]any{"hostname": host, "path": "/admin", "app_id": aB}); code != 409 {
			t.Errorf("B: route on %s = %d %v, want 409", host, code, m)
		}
	}

	// Lists hold B's own only.
	if list := listOf(t, b, "/api/projects"); len(list) != 1 || list[0]["id"] != pB {
		t.Errorf("B projects = %v", list)
	}
	for _, path := range []string{"/api/routes", "/api/redirects", "/api/registries", "/api/s3-connections",
		"/api/notification-channels", "/api/alert-rules", "/api/tokens", "/api/databases", "/api/deployments/active"} {
		if list := listOf(t, b, path); len(list) != 0 {
			t.Errorf("B %s = %v, want nothing of A's", path, list)
		}
	}
	// B's members, as its owner sees them: not A's.
	if users := listOf(t, e.inOrg(orgB["id"].(string)), "/api/users"); len(users) != 2 || users[1]["email"] != "bob@b.co" || users[1]["role"] != "admin" {
		t.Errorf("B users = %v", users)
	}
	if found := b.must(200, "GET", "/api/search?q=alpha", nil); strings.Contains(mustJSON(found), pA) {
		t.Errorf("B search found A's: %v", found)
	}
	if code, body := b.rawGet("/api/events"); code != 200 || strings.Contains(body, "Alpha") || strings.Contains(body, aA) {
		t.Errorf("B events = %d %s", code, body)
	}

	// B cannot step into A by naming it.
	if code, m := b.inOrg(store.DefaultOrgID).call("GET", "/api/projects", nil); code != 403 || errCode(m) != "not_member" {
		t.Errorf("B acting in A = %d %v", code, m)
	}

	// The web app's cookie: an organisation one is not in falls back to one's own; one
	// is in, is where the browser acts.
	if code, body := b.cookieGet(store.DefaultOrgID, "/api/projects"); code != 200 || strings.Contains(body, pA) || !strings.Contains(body, pB) {
		t.Errorf("B with A's cookie = %d %s", code, body)
	}
	if code, body := e.cookieGet(orgB["id"].(string), "/api/projects"); code != 200 || strings.Contains(body, pA) || !strings.Contains(body, pB) {
		t.Errorf("owner with B's cookie = %d %s", code, body)
	}

	// A token of B's acts in B, whatever it asks.
	tok := b.must(201, "POST", "/api/tokens", map[string]any{"name": "ci"})["token"].(string)
	if code, _ := e.bearer(tok, "GET", "/api/projects/"+pA, nil); code != 404 {
		t.Errorf("B token on A's project = %d", code)
	}
	if code, body := e.bearer(tok, "GET", "/api/projects", nil); code != 200 || strings.Contains(string(body), pA) || !strings.Contains(string(body), pB) {
		t.Errorf("B token projects = %d %s", code, body)
	}

	// A still has all of its own.
	e.must(200, "GET", "/api/projects/"+pA, nil)
	if list := listOf(t, e, "/api/projects"); len(list) != 1 || list[0]["id"] != pA {
		t.Errorf("A projects = %v", list)
	}

	// A platform admin may act in any organisation, as an owner.
	if me := e.inOrg(orgB["id"].(string)).must(200, "GET", "/api/auth/me", nil); me["role"] != "owner" {
		t.Errorf("platform admin in B = %v", me)
	}

	// Multi-tenant: the server's own is for platform admins only.
	e.srv.SetMultiTenant(true)
	for _, path := range []string{"/api/cron-jobs", "/api/orphans", "/api/settings/panel-backup", "/api/platform/orgs"} {
		if code, m := b.call("GET", path, nil); code != 403 {
			t.Errorf("B GET %s = %d %v, want 403", path, code, m)
		}
	}
	// The live stream is for everyone, the server's metrics in it are not.
	e.srv.SetHostMetrics(fakeHostMetrics{hostmetrics.Snapshot{CollectedAt: time.Now(), Hostname: "test-host"}})
	_, live, stopLive := b.stream("/api/changes?host=1", "")
	wantEvent(t, live, "ready", nil)
	b.must(200, "PATCH", "/api/projects/"+pB, map[string]any{"name": "Renamed"})
	wantEvent(t, live, "change", nil)
	stopLive()
	_, live, stopLive = e.stream("/api/changes?host=1", "")
	wantEvent(t, live, "ready", nil)
	wantEvent(t, live, "host", nil)
	stopLive()
	if code, m := b.call("PUT", "/api/settings/panel", map[string]any{}); code != 403 {
		t.Errorf("B PUT /api/settings/panel = %d %v, want 403", code, m)
	}
	if list := listOf(t, e, "/api/platform/orgs"); len(list) != 2 {
		t.Errorf("platform orgs = %v", list)
	}

	// A suspended organisation can only look.
	e.must(200, "PUT", "/api/platform/orgs/"+orgB["id"].(string)+"/status", map[string]any{"status": "suspended"})
	if code, m := b.call("POST", "/api/projects", map[string]any{"name": "More"}); code != 403 || errCode(m) != "org_suspended" {
		t.Errorf("suspended B created = %d %v", code, m)
	}
	b.must(200, "GET", "/api/projects/"+pB, nil)
	e.must(409, "PUT", "/api/platform/orgs/"+store.DefaultOrgID+"/status", map[string]any{"status": "suspended"})
}

func listOf(t *testing.T, e *env, path string) []map[string]any {
	t.Helper()
	code, body := e.rawGet(path)
	if code != 200 {
		t.Fatalf("GET %s = %d %s", path, code, body)
	}
	var out []map[string]any
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("GET %s: %v: %s", path, err, body)
	}
	return out
}

func (e *env) rawGet(path string) (int, string) {
	e.t.Helper()
	req, _ := http.NewRequest("GET", e.url+path, nil)
	if e.org != "" {
		req.Header.Set(orgHeader, e.org)
	}
	res, err := e.client.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(body)
}

// cookieGet is a GET with the organisation cookie the web app sets.
func (e *env) cookieGet(org, path string) (int, string) {
	e.t.Helper()
	req, _ := http.NewRequest("GET", e.url+path, nil)
	req.AddCookie(&http.Cookie{Name: orgCookie(), Value: org})
	res, err := e.client.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(body)
}

func errCode(m map[string]any) string {
	if e, ok := m["error"].(map[string]any); ok {
		c, _ := e["code"].(string)
		return c
	}
	return ""
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
