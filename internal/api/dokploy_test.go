package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"panel/internal/store"
)

type dokployRoundTrip func(*http.Request) (*http.Response, error)

func (f dokployRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// TestImportDokploy verifies the full staged migration flow against a simulated Dokploy
// API: dry-run preview, permission check, stopped app/database import reusing Dokploy's
// volumes and service aliases, registry matching, and idempotent route + redirect cutover.
func TestImportDokploy(t *testing.T) {
	e := newEnv(t)
	e.srv.authRate.max = 1000
	e.signIn()

	dokployAPI := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "dk-secret" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/project.all":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"projectId": "p-shop",
					"name":      "Shop",
					"env":       "DOMAIN=shop.example.com",
					"environments": []map[string]any{
						{
							"environmentId": "e-prod",
							"name":          "production",
							"applications": []map[string]any{
								{"applicationId": "a-web", "name": "Shop API"},
								{"applicationId": "a-worker", "name": "Worker"},
							},
							"postgres": []map[string]any{
								{"postgresId": "pg-1", "name": "shop-db"},
							},
						},
					},
				},
			})
		case "/api/application.one":
			switch r.URL.Query().Get("applicationId") {
			case "a-web":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"applicationId": "a-web",
					"name":          "Shop API",
					"appName":       "shop-api-srv",
					"sourceType":    "github",
					"buildType":     "nixpacks",
					"owner":         "acme",
					"repository":    "shop-api",
					"branch":        "main",
					"env":           "APP_HOST=${{project.DOMAIN}}\nDATABASE_URL=postgres://shop:pass@shop-db-srv:5432/shop",
					"domains": []map[string]any{
						{"host": "shop.example.com", "port": 3000, "path": "/", "https": true},
					},
					"redirects": []map[string]any{
						{"regex": `^https?://www\.shop\.example\.com/(.*)`, "replacement": "https://shop.example.com/$1", "permanent": true},
					},
				})
			case "a-worker":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"applicationId": "a-worker",
					"name":          "Worker",
					"appName":       "shop-worker-srv",
					"sourceType":    "docker",
					"dockerImage":   "ghcr.io/acme/worker:1.0",
				})
			default:
				http.NotFound(w, r)
			}
		case "/api/postgres.one":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"postgresId":       "pg-1",
				"name":             "shop-db",
				"appName":          "shop-db-srv",
				"dockerImage":      "postgres:16",
				"databaseName":     "shop",
				"databaseUser":     "shop",
				"databasePassword": "secret",
				"externalPort":     5434,
			})
		default:
			http.NotFound(w, r)
		}
	})
	e.srv.dokployHTTP = &http.Client{Transport: dokployRoundTrip(func(req *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		dokployAPI.ServeHTTP(rec, req)
		return rec.Result(), nil
	})}

	pid := e.must(201, "POST", "/api/projects", map[string]any{"name": "Shop"})["id"].(string)
	ghcr, err := e.srv.store.CreateRegistry(context.Background(), "ghcr", store.RegistryCredentials{Server: "ghcr.io", Username: "u", Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	endpoint := "/api/projects/" + pid + "/import/dokploy"
	creds := map[string]any{"url": "https://dokploy.example.test", "api_key": "dk-secret"}

	// Invalid API key surfaces as 502 dokploy_error.
	e.must(502, "POST", endpoint, map[string]any{"url": "https://dokploy.example.test", "api_key": "wrong", "dry_run": true})

	// Dry run previews everything without creating apps.
	dry := e.must(200, "POST", endpoint, map[string]any{"url": creds["url"], "api_key": creds["api_key"], "dry_run": true})
	if apps := dry["apps"].([]any); len(apps) != 3 || apps[0].(map[string]any)["status"] != "new" {
		t.Fatalf("dry run = %v", dry)
	}
	if len(e.list("/api/projects/"+pid+"/apps")) != 0 {
		t.Fatal("dry run created apps")
	}

	// Maintainer cannot import apps with published ports / aliases.
	m := e.join("m@b.co", "maintainer")
	m.must(403, "POST", endpoint, creds)

	// Stage 1: Import workloads stopped without routes (zero downtime while Traefik still runs).
	done := e.must(200, "POST", endpoint, creds)
	byName := map[string]map[string]any{}
	for _, raw := range done["apps"].([]any) {
		a := raw.(map[string]any)
		byName[a["name"].(string)] = a
	}
	if byName["worker"]["registry"] != "ghcr" {
		t.Fatalf("worker registry = %v", byName["worker"]["registry"])
	}
	worker := e.must(200, "GET", "/api/apps/"+byName["worker"]["id"].(string), nil)
	if worker["registry_id"] != ghcr.ID {
		t.Fatalf("worker registry_id = %v", worker["registry_id"])
	}

	db := e.must(200, "GET", "/api/apps/"+byName["shop-db"]["id"].(string), nil)
	if db["desired_state"] != "stopped" || db["strategy"] != "recreate" ||
		db["mounts"].([]any)[0].(map[string]any)["source"] != "shop-db-srv-data" ||
		db["aliases"].([]any)[0] != "shop-db-srv" ||
		db["ports"].([]any)[0].(map[string]any)["host_port"] != float64(5434) {
		t.Fatalf("shop-db = %v", db)
	}

	// Stage 2: Cutover run with routes: true creates routes and host redirects idempotently.
	cutover := e.must(200, "POST", endpoint, map[string]any{"url": creds["url"], "api_key": creds["api_key"], "routes": true})
	for _, raw := range cutover["apps"].([]any) {
		a := raw.(map[string]any)
		if a["status"] != "exists" {
			t.Fatalf("cutover app %s status = %s", a["name"], a["status"])
		}
		if a["name"] == "shop-api" {
			routes := a["routes"].([]any)
			if len(routes) != 1 || routes[0].(map[string]any)["hostname"] != "shop.example.com" || routes[0].(map[string]any)["status"] != "created" {
				t.Fatalf("routes = %v", routes)
			}
			redirects := a["redirects"].([]any)
			if len(redirects) != 1 || redirects[0].(map[string]any)["hostname"] != "www.shop.example.com" || redirects[0].(map[string]any)["status"] != "created" {
				t.Fatalf("redirects = %v", redirects)
			}
		}
	}

	// Running cutover again reports existing routes and redirects without duplicating.
	again := e.must(200, "POST", endpoint, map[string]any{"url": creds["url"], "api_key": creds["api_key"], "routes": true})
	apiApp := again["apps"].([]any)[0].(map[string]any)
	if apiApp["routes"].([]any)[0].(map[string]any)["status"] != "exists" ||
		apiApp["redirects"].([]any)[0].(map[string]any)["status"] != "exists" {
		t.Fatalf("third run = %v", apiApp)
	}
}

// Like Git sources and S3, only an admin may aim the panel at the server's own network.
func TestDokployImportNetworkAccess(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	calls := 0
	e.srv.dokployHTTP = &http.Client{Transport: dokployRoundTrip(func(*http.Request) (*http.Response, error) {
		calls++
		rec := httptest.NewRecorder()
		_, _ = rec.WriteString("[]")
		return rec.Result(), nil
	})}
	e.srv.lookupHost = func(_ context.Context, host string) ([]string, error) {
		if host == "metadata.example.test" {
			return []string{"169.254.169.254"}, nil
		}
		return []string{"203.0.113.7"}, nil
	}
	pid := e.must(201, "POST", "/api/projects", map[string]any{"name": "Shop"})["id"].(string)
	endpoint := "/api/projects/" + pid + "/import/dokploy"
	in := func(url string) map[string]any { return map[string]any{"url": url, "api_key": "k", "dry_run": true} }
	m := e.join("m@example.test", "maintainer")
	for _, url := range []string{"http://127.0.0.1:3000", " http://[::1]:3000/", "http://10.0.0.5", "https://metadata.example.test"} {
		m.must(403, "POST", endpoint, in(url))
	}
	if calls != 0 {
		t.Errorf("%d requests were made", calls)
	}
	m.call("POST", endpoint, in("https://dokploy.example.test"))
	if calls != 1 {
		t.Errorf("a public address: %d requests, want 1", calls)
	}
	e.call("POST", endpoint, in("http://127.0.0.1:3000")) // the same-server migration in the docs
	if calls != 2 {
		t.Errorf("an owner on loopback: %d requests, want 2", calls)
	}
}

// A name that resolves to a public address for the check and to the server itself for the
// connection must not lead there.
func TestDokployImportChecksTheAddressDialled(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	var calls atomic.Int32
	inside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte("[]"))
	}))
	defer inside.Close()
	e.srv.lookupHost = func(context.Context, string) ([]string, error) { return []string{"203.0.113.7"}, nil }
	pid := e.must(201, "POST", "/api/projects", map[string]any{"name": "Shop"})["id"].(string)
	in := map[string]any{"url": strings.Replace(inside.URL, "127.0.0.1", "localhost", 1), "api_key": "k", "insecure_tls": true, "dry_run": true}
	m := e.join("m@example.test", "maintainer")
	if out := m.must(502, "POST", "/api/projects/"+pid+"/import/dokploy", in); calls.Load() != 0 || !strings.Contains(fmt.Sprint(out), "inside the server's own network") {
		t.Errorf("a maintainer: %d requests, %v", calls.Load(), out)
	}
	e.call("POST", "/api/projects/"+pid+"/import/dokploy", in)
	if calls.Load() != 1 {
		t.Errorf("an owner: %d requests, want 1", calls.Load())
	}
}

func dokploySnapshot(projects ...map[string]any) map[string]any {
	return map[string]any{"projects": projects}
}

func dokployProject(id, appID, name, host string) map[string]any {
	return map[string]any{"projectId": id, "name": id, "applications": []map[string]any{{
		"applicationId": appID, "name": name, "sourceType": "docker", "dockerImage": "nginx:1",
		"domains": []map[string]any{{"host": host, "path": "/", "https": true}},
	}}}
}

// Two Dokploy projects, or an app made by hand, may use one name: domains must go to the
// app that was imported from the same Dokploy resource.
func TestDokployImportMatchesBySource(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	pid := e.must(201, "POST", "/api/projects", map[string]any{"name": "Shop"})["id"].(string)
	byHand := e.must(201, "POST", "/api/projects/"+pid+"/apps", map[string]any{"name": "web", "image": "nginx:1", "port": 80})["id"].(string)
	endpoint := "/api/projects/" + pid + "/import/dokploy"
	snap := dokploySnapshot(dokployProject("A", "app-a", "web", "a.example.test"), dokployProject("B", "app-b", "web", "b.example.test"))
	run := func(project string, routes bool) map[string]any {
		t.Helper()
		out := e.must(200, "POST", endpoint, map[string]any{"snapshot": snap, "project_ids": []string{project}, "routes": routes})
		return out["apps"].([]any)[0].(map[string]any)
	}
	a, b := run("A", false), run("B", false)
	if a["status"] != "created" || b["status"] != "created" || a["name"] != "web-2" || b["name"] != "web-3" {
		t.Fatalf("a = %v, b = %v", a, b)
	}
	// The cutover, in another order and after a rename, still finds each one.
	e.must(200, "PATCH", "/api/apps/"+a["id"].(string), map[string]any{"name": "front"})
	b2, a2 := run("B", true), run("A", true)
	if a2["status"] != "exists" || a2["id"] != a["id"] || a2["name"] != "front" || b2["status"] != "exists" || b2["id"] != b["id"] {
		t.Fatalf("cutover: a = %v, b = %v", a2, b2)
	}
	for host, want := range map[string]any{"a.example.test": a["id"], "b.example.test": b["id"]} {
		routes, err := e.srv.store.HostRoutes(context.Background(), host)
		if err != nil || len(routes) != 1 || routes[0].AppID != want || routes[0].AppID == byHand {
			t.Errorf("%s = %+v, want app %v (%v)", host, routes, want, err)
		}
	}
	if n := len(e.list("/api/projects/" + pid + "/apps")); n != 3 {
		t.Errorf("%d apps, want 3", n)
	}
}

// An app Dokyr cannot hold is skipped with a note; the others are still imported.
func TestDokployImportSkipsInvalidApps(t *testing.T) {
	e := newEnv(t)
	e.srv.authRate.max = 1000
	e.signIn()
	pid := e.must(201, "POST", "/api/projects", map[string]any{"name": "Shop"})["id"].(string)
	endpoint := "/api/projects/" + pid + "/import/dokploy"

	web := map[string]any{
		"applicationId": "a-web", "name": "web", "appName": "web-srv", "sourceType": "git",
		"customGitUrl": "https://bob:s3cret@git.example.test/acme/web.git", "customGitBranch": "main",
		"domains": []map[string]any{{"host": "web.example.test", "https": true}},
	}
	snapshot := dokploySnapshot(
		map[string]any{"projectId": "p-1", "name": "One", "applications": []map[string]any{web}},
		dokployProject("p-2", "a-api", "api", "api.example.test"),
	)

	for _, dryRun := range []bool{true, false} {
		out := e.must(200, "POST", endpoint, map[string]any{"snapshot": snapshot, "dry_run": dryRun, "routes": !dryRun})
		apps := out["apps"].([]any)
		if len(apps) != 1 || apps[0].(map[string]any)["name"] != "api" {
			t.Fatalf("dry_run %v: apps = %v", dryRun, apps)
		}
		if !dryRun {
			routes := apps[0].(map[string]any)["routes"].([]any)
			if len(routes) != 1 || routes[0].(map[string]any)["hostname"] != "api.example.test" {
				t.Fatalf("routes = %v", routes)
			}
		}
		skipped := false
		for _, raw := range out["notes"].([]any) {
			n := raw.(map[string]any)
			if strings.Contains(n["text"].(string), "s3cret") {
				t.Fatalf("note shows the repository's password: %v", n)
			}
			skipped = skipped || n["app"] == "web" && n["kind"] == "skipped" && strings.Contains(n["text"].(string), "git_repository")
		}
		if !skipped {
			t.Fatalf("dry_run %v: no note for the skipped app: %v", dryRun, out["notes"])
		}
	}

	// Once corrected in Dokploy, the next import adds it.
	web["customGitUrl"] = "https://git.example.test/acme/web.git"
	status := map[string]any{}
	for _, raw := range e.must(200, "POST", endpoint, map[string]any{"snapshot": snapshot})["apps"].([]any) {
		a := raw.(map[string]any)
		status[a["name"].(string)] = a["status"]
	}
	if status["web"] != "created" || status["api"] != "exists" {
		t.Fatalf("after the correction: %v", status)
	}
}

// However a hostname is written, a path of another team's hostname is not for the taking.
func TestDokployImportOtherTeamsHostname(t *testing.T) {
	e := newEnv(t)
	e.srv.authRate.max = 1000
	e.signIn()
	pid := e.must(201, "POST", "/api/projects", map[string]any{"name": "Shop"})["id"].(string)
	appID := e.must(201, "POST", "/api/projects/"+pid+"/apps", map[string]any{"name": "web", "image": "nginx:1", "port": 80})["id"].(string)
	e.must(201, "POST", "/api/routes", map[string]any{"hostname": "victim.example.test", "path": "/", "app_id": appID})

	org := e.must(201, "POST", "/api/orgs", map[string]any{"name": "Beta"})["id"].(string)
	b := e.inOrg(org).join("bob@example.test", "admin")
	bpid := b.must(201, "POST", "/api/projects", map[string]any{"name": "Mine"})["id"].(string)
	for i, host := range []string{"victim.example.test", "victim.example.test.", "VICTIM.example.test.", "https://victim.example.test"} {
		id := string(rune('a' + i))
		p := dokployProject(id, id, "app-"+id, host)
		p["applications"].([]map[string]any)[0]["domains"].([]map[string]any)[0]["path"] = "/account"
		out := b.must(200, "POST", "/api/projects/"+bpid+"/import/dokploy", map[string]any{"snapshot": dokploySnapshot(p), "routes": true})
		rt := out["apps"].([]any)[0].(map[string]any)["routes"].([]any)[0].(map[string]any)
		if rt["status"] != "skipped" {
			t.Errorf("%q = %v", host, rt)
		}
	}
	// Nor does the answer say which app or target of theirs has it.
	e.must(201, "POST", "/api/redirects", map[string]any{"hostname": "old.example.test", "target": "secret.example.test"})
	p := dokployProject("z", "z", "app-z", "victim.example.test")
	p["applications"].([]map[string]any)[0]["redirects"] = []map[string]any{{"regex": `^https?://old.example.test/(.*)`, "replacement": "https://mine.example.test/${1}", "permanent": true}}
	out := b.must(200, "POST", "/api/projects/"+bpid+"/import/dokploy", map[string]any{"snapshot": dokploySnapshot(p), "routes": true})
	notes := fmt.Sprint(out["notes"])
	if strings.Count(notes, "another team uses this hostname") != 2 || strings.Contains(notes, "routed to") || strings.Contains(notes, "secret.example.test") {
		t.Errorf("notes = %s", notes)
	}
	routes, err := e.srv.store.HostRoutes(context.Background(), "victim.example.test")
	if err != nil || len(routes) != 1 || routes[0].AppID != appID {
		t.Errorf("routes = %+v, %v", routes, err)
	}
}

// The API key must not cross the internet unencrypted without the caller's word.
func TestDokployImportPlainHTTP(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	calls := 0
	e.srv.dokployHTTP = &http.Client{Transport: dokployRoundTrip(func(*http.Request) (*http.Response, error) {
		calls++
		rec := httptest.NewRecorder()
		_, _ = rec.WriteString("[]")
		return rec.Result(), nil
	})}
	e.srv.lookupHost = func(_ context.Context, host string) ([]string, error) {
		if host == "dokploy" {
			return []string{"10.0.1.5"}, nil
		}
		return []string{"203.0.113.7"}, nil
	}
	pid := e.must(201, "POST", "/api/projects", map[string]any{"name": "Shop"})["id"].(string)
	for _, tc := range []struct {
		url      string
		insecure bool
		sent     int
	}{
		{"http://dokploy.example.test:3000", false, 0},
		{"http://203.0.113.7:3000", false, 0},
		{"http://203.0.113.7:3000", true, 1},
		{"http://dokploy:3000", false, 1},
		{"https://dokploy.example.test", false, 1},
	} {
		calls = 0
		e.call("POST", "/api/projects/"+pid+"/import/dokploy", map[string]any{"url": tc.url, "api_key": "k", "insecure_tls": tc.insecure, "dry_run": true})
		if calls != tc.sent {
			t.Errorf("%s insecure=%v: %d requests, want %d", tc.url, tc.insecure, calls, tc.sent)
		}
	}
}

type unservedProxy struct{ fakeProxy }

func (*unservedProxy) Unserved() []string { return []string{"a.example.test"} }

func TestDokployImportSaysWhatIsNotServed(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	e.srv.SetProxy(&unservedProxy{})
	pid := e.must(201, "POST", "/api/projects", map[string]any{"name": "Shop"})["id"].(string)
	snap := dokploySnapshot(dokployProject("A", "app-a", "web", "a.example.test"), dokployProject("B", "app-b", "api", "b.example.test"))
	out := e.must(200, "POST", "/api/projects/"+pid+"/import/dokploy", map[string]any{"snapshot": snap, "routes": true})
	notes, _ := json.Marshal(out["notes"])
	if !strings.Contains(string(notes), "a.example.test: the route is saved but not served") || strings.Contains(string(notes), "b.example.test") {
		t.Errorf("notes = %s", notes)
	}
}

// Each service of a Compose stack is an app of its own: chosen one by one, on the stack's
// volumes, and found again by the next import.
func TestImportDokployStack(t *testing.T) {
	e := newEnv(t)
	e.srv.authRate.max = 1000
	e.signIn()
	pid := e.must(201, "POST", "/api/projects", map[string]any{"name": "Blog"})["id"].(string)
	endpoint := "/api/projects/" + pid + "/import/dokploy"
	snapshot := dokploySnapshot(map[string]any{"projectId": "p", "name": "Blog", "compose": []map[string]any{{
		"composeId": "c1", "name": "blog", "appName": "blog-x1", "sourceType": "raw",
		"composeFile": "services:\n  web:\n    image: ghost:5\n    environment: {DB_HOST: db}\n  db:\n    image: mysql:8\n    volumes: ['data:/var/lib/mysql']\nvolumes: {data: {}}\n",
		"domains":     []map[string]any{{"host": "blog.example.test", "port": 2368, "https": true, "serviceName": "web"}},
	}}})
	list := func(body map[string]any) map[string]map[string]any {
		t.Helper()
		body["snapshot"] = snapshot
		out := map[string]map[string]any{}
		for _, raw := range e.must(200, "POST", endpoint, body)["apps"].([]any) {
			a := raw.(map[string]any)
			out[a["name"].(string)] = a
		}
		return out
	}
	apps := list(map[string]any{"dry_run": true})
	web, db := apps["blog-web"], apps["blog-db"]
	if web == nil || db == nil || web["kind"] != "compose" || web["port"] != 2368.0 || web["copy"] != nil || fmt.Sprint(db["volumes"]) != "[blog-x1_data]" {
		t.Fatalf("apps = %v", apps)
	}
	apps = list(map[string]any{"sources": []any{db["source"]}})
	if len(apps) != 1 || apps["blog-db"]["status"] != "created" {
		t.Fatalf("one service = %v", apps)
	}
	apps = list(map[string]any{"routes": true})
	if apps["blog-db"]["status"] != "exists" || apps["blog-web"]["status"] != "created" || len(apps["blog-web"]["routes"].([]any)) != 1 {
		t.Fatalf("all services = %v", apps)
	}
}
