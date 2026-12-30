package api

import (
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"panel/internal/database"
	"panel/internal/secret"
	"panel/internal/store"
)

// signedInRoutes are the patterns of server.go behind requireAuth, with the rest of the
// line each is registered on.
func signedInRoutes(t *testing.T) map[string]string {
	t.Helper()
	src, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, m := range regexp.MustCompile(`mux\.Handle(?:Func)?\("([^"]+)", (.*requireAuth.*)`).FindAllStringSubmatch(string(src), -1) {
		out[m[1]] = m[2]
	}
	if len(out) < 150 {
		t.Fatalf("found %d routes behind requireAuth in server.go: the pattern no longer matches how routes are registered", len(out))
	}
	return out
}

// TestViewerRoutes: someone decided for every GET route whether a viewer may call it, and
// no list names a route that is gone.
func TestViewerRoutes(t *testing.T) {
	routes := signedInRoutes(t)
	for pattern, handler := range routes {
		gated := false
		for _, gate := range []string{"adminOnly(", "ownerOnly(", "serverOwnerOnly(", "platformOnly("} {
			gated = gated || strings.Contains(handler, gate)
		}
		if gated || ownRoute(patternPath(pattern)) {
			continue
		}
		if strings.HasPrefix(pattern, "GET ") && !viewerRoutes[pattern] && !hiddenFromViewers[pattern] {
			t.Errorf("%s: add it to viewerRoutes, or to hiddenFromViewers", pattern)
		}
		if strings.HasPrefix(pattern, "GET ") && !limitedRoutes[pattern] && !limitedOut[pattern] && !projectRoute(patternPath(pattern)) {
			t.Errorf("%s: add it to limitedRoutes, or to limitedOut", pattern)
		}
	}
	for name, list := range map[string]map[string]bool{"viewerRoutes": viewerRoutes, "hiddenFromViewers": hiddenFromViewers,
		"limitedRoutes": limitedRoutes, "limitedOut": limitedOut} {
		for pattern := range list {
			if routes[pattern] == "" {
				t.Errorf("%s: %s is not a route", name, pattern)
			}
		}
	}
	for pattern := range viewerRoutes {
		if hiddenFromViewers[pattern] {
			t.Errorf("%s is both open and hidden", pattern)
		}
		if !strings.HasPrefix(pattern, "GET ") && !strings.HasSuffix(pattern, "/favorite") {
			t.Errorf("%s: a viewer changes nothing", pattern)
		}
	}
	for pattern := range limitedRoutes {
		if limitedOut[pattern] {
			t.Errorf("%s is both open and closed", pattern)
		}
	}
}

// accessEnv is a panel with two projects, each with an app, a database, a domain, a
// redirect and a volume.
type accessEnv struct {
	*env
	svc          *database.Service
	mine, theirs accessSide
}

type accessSide struct{ project, app, database, route, redirect, host, deployment, volume string }

func newAccessEnv(t *testing.T) *accessEnv {
	t.Helper()
	e := newEnv(t)
	e.srv.authRate.max = 1000
	box, err := secret.LoadOrCreate(t.TempDir() + "/key")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.srv.store.UseSecrets(t.Context(), box); err != nil {
		t.Fatal(err)
	}
	e.signIn()
	svc := database.New(t.Context(), e.srv.store, databaseTestHost{e.ex})
	svc.Poll = time.Millisecond
	t.Cleanup(svc.Wait)
	e.srv.SetDatabases(svc)
	side := func(name string) accessSide {
		t.Helper()
		var s accessSide
		id := func(m map[string]any) string { return m["id"].(string) }
		s.host, s.volume = name+".example.com", name+"-data"
		s.project = id(e.must(201, "POST", "/api/projects", map[string]any{"name": name}))
		s.app = id(e.must(201, "POST", "/api/projects/"+s.project+"/apps", map[string]any{"name": name + "-web", "image": "nginx:1", "port": 80, "vpc": name + "-net",
			"environment": map[string]string{"PLAIN": name + "-value", "HIDDEN": name + "-secret"}, "environment_meta": map[string]any{"HIDDEN": map[string]any{"scope": "runtime", "secret": true}},
			"mounts": []map[string]any{{"type": "volume", "source": s.volume, "target": "/data"}, {"type": "file", "target": "/etc/app.conf", "content": name + "-file"}}}))
		s.database = id(e.must(202, "POST", "/api/databases", map[string]any{"project_id": s.project, "name": name + "-db", "engine": "mariadb", "version": "11.8",
			"database_name": "app", "username": "app"}))
		svc.Wait()
		s.route = id(e.must(201, "POST", "/api/routes", map[string]any{"hostname": s.host, "app_id": s.app}))
		s.redirect = id(e.must(201, "POST", "/api/redirects", map[string]any{"hostname": "www." + s.host, "target": s.host}))
		s.deployment = id(e.must(202, "POST", "/api/apps/"+s.app+"/deploy", nil))
		return s
	}
	return &accessEnv{env: e, svc: svc, mine: side("mine"), theirs: side("theirs")}
}

// member invites an email with a role, limited to projects unless there are none.
func (e *accessEnv) member(email, role string, projects ...string) *env {
	e.t.Helper()
	in := map[string]any{"email": email, "role": role}
	if len(projects) > 0 {
		in["all_projects"], in["project_ids"] = false, projects
	}
	inv := e.must(201, "POST", "/api/invites", in)
	m := e.as()
	m.must(201, "POST", "/api/invites/accept", map[string]any{"token": inv["token"], "password": "member-pass"})
	return m
}

func (e *env) userID(email string) string {
	e.t.Helper()
	for _, u := range e.list("/api/users") {
		if u["email"] == email {
			return u["id"].(string)
		}
	}
	e.t.Fatalf("no user %s", email)
	return ""
}

// TestViewer: a viewer sees the projects and changes nothing, reaches no shell and no
// password, and gets the names of an app's variables without what they hold.
func TestViewer(t *testing.T) {
	e := newAccessEnv(t)
	v := e.member("v@b.co", "viewer")
	a, d, p := "/api/apps/"+e.mine.app, "/api/databases/"+e.mine.database, "/api/projects/"+e.mine.project

	if n := len(v.list("/api/projects")); n != 2 {
		t.Fatalf("a viewer sees %d projects", n)
	}
	for _, path := range []string{p, p + "/apps", p + "/databases", a, a + "/deployments", a + "/routes", d, d + "/catalog", d + "/backups",
		"/api/deployments/" + e.mine.deployment, "/api/routes", "/api/redirects", "/api/databases", "/api/events", "/api/search?q=mine", "/api/registries",
		"/api/s3-connections", "/api/notification-channels", "/api/alert-rules", "/api/settings/panel", "/api/auth/sessions", "/api/tokens"} {
		if code, body := v.raw("GET", path, nil); code != 200 {
			t.Errorf("GET %s = %d %s", path, code, body)
		}
	}
	for _, path := range []string{a + "/terminal", "/api/host/terminal", d + "/connection", d + "/adminer/", p + "/environment", a + "/deploy-hook", a + "/managed-copy",
		"/api/users", "/api/invites", "/api/cron-jobs", "/api/orphans"} {
		if code, body := v.raw("GET", path, nil); code != 403 {
			t.Errorf("GET %s = %d %s, want 403", path, code, body)
		}
	}
	for _, w := range []struct {
		method, path string
		body         any
	}{
		{"POST", "/api/projects", map[string]any{"name": "New"}},
		{"PATCH", p, map[string]any{"name": "New"}},
		{"DELETE", p, nil},
		{"PUT", p + "/environment", map[string]any{"environment": map[string]string{}}},
		{"POST", p + "/apps", map[string]any{"name": "x", "image": "nginx:1", "port": 80}},
		{"PATCH", a, map[string]any{"name": "x"}},
		{"DELETE", a, nil},
		{"POST", a + "/deploy", nil},
		{"POST", a + "/stop", nil},
		{"POST", a + "/deploy-hook", nil},
		{"DELETE", a + "/deploy-hook", nil},
		{"POST", "/api/deployments/" + e.mine.deployment + "/cancel", nil},
		{"POST", "/api/routes", map[string]any{"hostname": "x.example.com", "app_id": e.mine.app}},
		{"DELETE", "/api/routes/" + e.mine.route, nil},
		{"POST", "/api/databases", map[string]any{"project_id": e.mine.project, "name": "x", "engine": "redis", "version": "8"}},
		{"POST", d + "/stop", nil},
		{"POST", d + "/users", map[string]any{}},
		{"POST", "/api/registries", map[string]any{}},
		{"PUT", "/api/settings/builds", map[string]any{}},
		{"DELETE", "/api/settings/builds", nil},
		{"POST", "/api/updates/check", nil},
		{"POST", "/api/onboarding/complete", nil},
	} {
		if code, body := v.raw(w.method, w.path, w.body); code != 403 {
			t.Errorf("%s %s = %d %s, want 403", w.method, w.path, code, body)
		}
	}

	// Their favorites and tokens are theirs, and a token can do no more than they can.
	v.must(204, "PUT", p+"/favorite", nil)
	v.must(204, "DELETE", p+"/favorite", nil)
	tok := v.must(201, "POST", "/api/tokens", map[string]any{"name": "ci"})["token"].(string)
	if code, body := e.bearer(tok, "POST", a+"/stop", nil); code != 403 {
		t.Errorf("a viewer's token stops an app: %d %s", code, body)
	}
	if code, body := e.bearer(tok, "GET", a, nil); code != 200 {
		t.Errorf("a viewer's token reads an app: %d %s", code, body)
	}

	// Variables: names, no values, one by one or in the list.
	for _, path := range []string{a, p + "/apps"} {
		_, raw := v.raw("GET", path, nil)
		body := string(raw)
		if !strings.Contains(body, "PLAIN") || !strings.Contains(body, "HIDDEN") {
			t.Errorf("%s: no variable names: %s", path, body)
		}
		for _, leak := range []string{"mine-value", "mine-secret", "mine-file"} {
			if strings.Contains(body, leak) {
				t.Errorf("%s shows a viewer %q", path, leak)
			}
		}
	}
	if app := e.must(200, "GET", a, nil); app["environment"].(map[string]any)["PLAIN"] != "mine-value" {
		t.Errorf("the owner lost the values: %v", app["environment"])
	}
}

// TestLimitedMember: a member limited to one project finds nothing of the other, by ID, in
// lists or through what the two could share, and works normally in their own.
func TestLimitedMember(t *testing.T) {
	e := newAccessEnv(t)
	m := e.member("m@b.co", "maintainer", e.mine.project)
	mine, theirs := e.mine, e.theirs

	me := m.must(200, "GET", "/api/auth/me", nil)
	if ids := me["project_ids"].([]any); me["all_projects"] != false || len(ids) != 1 || ids[0] != mine.project {
		t.Fatalf("me = %v", me)
	}

	// Lists and searches.
	for _, path := range []string{"/api/projects", "/api/databases", "/api/routes", "/api/redirects", "/api/vpcs", "/api/deployments/active", "/api/events",
		"/api/events/search", "/api/search?q=example", "/api/search?q=theirs", "/api/search?q=", "/api/backups", "/api/alert-rules", "/api/apps/" + mine.app + "/databases"} {
		code, body := m.raw("GET", path, nil)
		if code != 200 || strings.Contains(string(body), "theirs") || strings.Contains(string(body), theirs.project) {
			t.Errorf("GET %s = %d %s", path, code, body)
		}
	}
	for _, path := range []string{"/api/projects", "/api/databases", "/api/routes", "/api/redirects", "/api/vpcs", "/api/search?q=mine", "/api/events", "/api/backups"} {
		if _, body := m.raw("GET", path, nil); !strings.Contains(string(body), "mine") {
			t.Errorf("GET %s misses their own project: %s", path, body)
		}
	}

	// By ID.
	for _, path := range []string{"/api/projects/" + theirs.project, "/api/projects/" + theirs.project + "/apps", "/api/projects/" + theirs.project + "/environment", "/api/apps/" + theirs.app,
		"/api/apps/" + theirs.app + "/logs/stream", "/api/apps/" + theirs.app + "/terminal", "/api/databases/" + theirs.database, "/api/databases/" + theirs.database + "/connection",
		"/api/databases/" + theirs.database + "/adminer/", "/api/deployments/" + theirs.deployment, "/api/deployments/" + theirs.deployment + "/log", "/api/hosts/" + theirs.host + "/dns"} {
		if code, body := m.raw("GET", path, nil); code != 404 {
			t.Errorf("GET %s = %d %s, want 404", path, code, body)
		}
	}
	m.must(404, "PATCH", "/api/routes/"+theirs.route, map[string]any{"path": "/x"})
	m.must(404, "PATCH", "/api/hosts/"+theirs.host, map[string]any{"tls_mode": "http_only"})
	m.must(404, "POST", "/api/apps/"+theirs.app+"/deploy", nil)

	// In a body.
	m.must(422, "PUT", "/api/apps/"+mine.app+"/project", map[string]any{"project_id": theirs.project})
	m.must(422, "POST", "/api/databases", map[string]any{"project_id": theirs.project, "name": "x", "engine": "redis", "version": "8"})
	m.must(422, "POST", "/api/routes", map[string]any{"hostname": "new.example.com", "app_id": theirs.app})
	m.must(422, "POST", "/api/apps/"+mine.app+"/database", map[string]any{"instance_id": theirs.database, "variables": map[string]string{"DB": "URL"}})

	// Through what projects can share: a domain, a network, a volume.
	m.must(409, "POST", "/api/routes", map[string]any{"hostname": theirs.host, "path": "/api", "app_id": mine.app})
	m.must(422, "POST", "/api/redirects", map[string]any{"hostname": "old.example.com", "target": theirs.host})
	m.must(422, "POST", "/api/redirects", map[string]any{"hostname": "old.example.com", "target": "nowhere.example.com"})
	m.must(403, "PUT", "/api/apps/"+mine.app+"/vpc", map[string]any{"vpc": "theirs-net"})
	m.must(403, "PUT", "/api/databases/"+mine.database+"/placement", map[string]any{"vpc": "theirs-net"})
	m.must(403, "POST", "/api/projects/"+mine.project+"/apps", map[string]any{"name": "x", "image": "nginx:1", "port": 80, "vpc": "theirs-net"})
	m.must(403, "POST", "/api/projects/"+mine.project+"/apps", map[string]any{"name": "x", "image": "nginx:1", "port": 80,
		"mounts": []map[string]any{{"type": "volume", "source": theirs.volume, "target": "/data"}}})
	m.must(403, "PATCH", "/api/apps/"+mine.app, map[string]any{"mounts": []map[string]any{{"type": "volume", "source": theirs.volume, "target": "/data"}}})

	// What the whole team shares.
	for _, w := range []struct{ method, path string }{{"POST", "/api/projects"}, {"GET", "/api/agents"}, {"GET", "/api/docker/metrics"}, {"GET", "/api/object-store"},
		{"POST", "/api/registries"}, {"POST", "/api/s3-connections"}, {"POST", "/api/git-sources/gitlab"}, {"PUT", "/api/settings/builds"}, {"GET", "/api/users"},
		{"GET", "/api/settings/panel-backup"}, {"GET", "/api/registry/tokens"}} {
		if code, body := m.raw(w.method, w.path, map[string]any{"name": "New"}); code != 403 {
			t.Errorf("%s %s = %d %s, want 403", w.method, w.path, code, body)
		}
	}

	// Their own project works as before.
	app := m.must(201, "POST", "/api/projects/"+mine.project+"/apps", map[string]any{"name": "api", "image": "nginx:1", "port": 80, "vpc": "mine-net",
		"mounts": []map[string]any{{"type": "volume", "source": mine.volume, "target": "/data"}}})["id"].(string)
	m.must(201, "POST", "/api/routes", map[string]any{"hostname": mine.host, "path": "/api", "app_id": app})
	m.must(201, "POST", "/api/redirects", map[string]any{"hostname": "old." + mine.host, "target": mine.host})
	m.must(200, "PATCH", "/api/apps/"+mine.app, map[string]any{"port": 81})
	m.must(202, "POST", "/api/apps/"+app+"/deploy", nil)

	// A database every project may use is theirs to connect to, not to open.
	shared := e.must(202, "POST", "/api/databases", map[string]any{"project_id": theirs.project, "name": "common", "engine": "mariadb", "version": "11.8",
		"database_name": "app", "username": "app", "vpc": ""})["id"].(string)
	e.svc.Wait()
	connect := map[string]any{"instance_id": shared, "variables": map[string]string{"DB": "URL"}}
	m.must(422, "POST", "/api/apps/"+mine.app+"/database", connect)
	e.must(200, "PUT", "/api/databases/"+shared+"/sharing", map[string]any{"shared": true})
	m.must(200, "POST", "/api/apps/"+mine.app+"/database", connect)
	if _, body := m.raw("GET", "/api/apps/"+mine.app+"/databases", nil); !strings.Contains(string(body), `"common"`) || strings.Contains(string(body), "theirs-db") {
		t.Errorf("databases to connect to = %s", body)
	}
	m.must(404, "GET", "/api/databases/"+shared, nil)
	m.must(404, "GET", "/api/databases/"+shared+"/connection", nil)
}

// TestProjectAccessChanges: an owner changes what a member sees, which applies to their
// next request, their token included; a role that sees everything lifts the limit.
func TestProjectAccessChanges(t *testing.T) {
	e := newAccessEnv(t)
	m := e.member("m@b.co", "maintainer")
	id := e.userID("m@b.co")
	path := "/api/users/" + id
	tok := m.must(201, "POST", "/api/tokens", map[string]any{"name": "ci"})["token"].(string)
	sees := func(want int) {
		t.Helper()
		if got := len(m.list("/api/projects")); got != want {
			t.Fatalf("sees %d projects, want %d", got, want)
		}
	}
	sees(2)

	e.must(422, "PATCH", path, map[string]any{})
	e.must(422, "PATCH", path, map[string]any{"all_projects": false})
	e.must(422, "PATCH", path, map[string]any{"project_ids": []string{}})
	e.must(422, "PATCH", path, map[string]any{"project_ids": []string{"nope"}})
	e.must(422, "PATCH", path, map[string]any{"role": "admin", "project_ids": []string{e.mine.project}})
	e.must(422, "POST", "/api/invites", map[string]any{"email": "x@b.co", "role": "admin", "project_ids": []string{e.mine.project}})
	e.must(422, "POST", "/api/invites", map[string]any{"email": "x@b.co", "role": "viewer", "all_projects": false})
	sees(2)

	if u := e.must(200, "PATCH", path, map[string]any{"project_ids": []string{e.mine.project}}); u["role"] != "maintainer" || u["all_projects"] != false {
		t.Fatalf("limited = %v", u)
	}
	sees(1)
	if code, body := e.bearer(tok, "GET", "/api/apps/"+e.theirs.app, nil); code != http.StatusNotFound {
		t.Fatalf("their token still reads the other project: %d %s", code, body)
	}
	// The other limited role keeps the choice.
	if u := e.must(200, "PATCH", path, map[string]any{"role": "viewer"}); u["all_projects"] != false || len(u["project_ids"].([]any)) != 1 {
		t.Fatalf("as a viewer = %v", u)
	}
	sees(1)
	if u := e.must(200, "PATCH", path, map[string]any{"role": "admin"}); u["all_projects"] != true || len(u["project_ids"].([]any)) != 0 {
		t.Fatalf("as an admin = %v", u)
	}
	sees(2)
	e.must(200, "PATCH", path, map[string]any{"role": "maintainer", "all_projects": false, "project_ids": []string{e.mine.project, e.theirs.project}})
	sees(2)
	e.must(200, "PATCH", path, map[string]any{"project_ids": []string{e.theirs.project}})

	// Without any project left they see nothing, rather than everything.
	if _, err := e.srv.store.GetProject(t.Context(), e.theirs.project); err != nil {
		t.Fatal(err)
	}
	if err := e.srv.store.UpdateMember(t.Context(), id, "maintainer", store.ProjectAccess{}); err != nil {
		t.Fatal(err)
	}
	sees(0)
	m.must(404, "GET", "/api/apps/"+e.theirs.app, nil)
	e.must(200, "PATCH", path, map[string]any{"all_projects": true})
	sees(2)
}
