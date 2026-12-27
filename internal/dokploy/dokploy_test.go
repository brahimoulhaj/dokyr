package dokploy

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"panel/internal/compose"
	"panel/internal/store"
)

func TestFetchAndConvert(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "secret-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/project.all":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"projectId": "proj-1",
					"name":      "Shop",
					"env":       "APP_DOMAIN=shop.example.com\n",
					"environments": []map[string]any{
						{
							"environmentId": "env-1",
							"name":          "production",
							"env":           "LOG_LEVEL=info",
							"applications": []map[string]any{
								{"applicationId": "app-1", "name": "Shop Web"},
							},
							"postgres": []map[string]any{
								{"postgresId": "pg-1", "name": "shop_db"},
							},
							"redis": []map[string]any{
								{"redisId": "rd-1", "name": "cache"},
							},
						},
					},
				},
			})
		case "/api/application.one":
			if r.URL.Query().Get("applicationId") != "app-1" {
				http.NotFound(w, r)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"applicationId": "app-1",
				"name":          "Shop Web",
				"appName":       "shop-web-abc123",
				"sourceType":    "github",
				"buildType":     "dockerfile",
				"owner":         "acme",
				"repository":    "shop-web",
				"branch":        "main",
				"buildPath":     "./apps/web",
				"dockerfile":    "./Dockerfile.prod",
				"env":           "# comment\nPUBLIC_URL=https://${{project.APP_DOMAIN}}\nLOG_LEVEL=${{environment.LOG_LEVEL}}\nDATABASE_URL=\"postgres://shop:pass@shop-db-xyz:5432/shop\"",
				"memoryLimit":   "536870912",
				"cpuLimit":      "1500000000",
				"watchPaths":    []string{"apps/web/**"},
				"mounts": []map[string]any{
					{"type": "volume", "volumeName": "shop-uploads", "mountPath": "/app/uploads"},
					{"type": "bind", "hostPath": "/srv/shared", "mountPath": "/app/shared"},
					{"type": "file", "mountPath": "/app/config", "filePath": "app.toml", "content": "mode = 'prod'\n"},
				},
				"domains": []map[string]any{
					{"host": "shop.example.com", "port": 3000, "path": "/", "https": true},
					{"host": "api.example.com", "port": 3000, "path": "/v1", "https": true, "stripPath": true},
				},
				"redirects": []map[string]any{
					{"regex": `^https?://www\.shop\.example\.com/(.*)`, "replacement": "https://shop.example.com/$1", "permanent": true},
					{"regex": `^https?://shop\.example\.com/old/(.*)`, "replacement": "https://shop.example.com/new/$1", "permanent": true},
				},
			})
		case "/api/postgres.one":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"postgresId":       "pg-1",
				"name":             "shop_db",
				"appName":          "shop-db-xyz",
				"dockerImage":      "postgres:16-alpine",
				"databaseName":     "shop",
				"databaseUser":     "shop",
				"databasePassword": "secret",
				"externalPort":     5433,
			})
		case "/api/redis.one":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"redisId":          "rd-1",
				"name":             "cache",
				"appName":          "shop-cache-1",
				"dockerImage":      "redis:7-alpine",
				"databasePassword": "rpass",
			})
		default:
			http.NotFound(w, r)
		}
	})
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Result(), nil
	})}
	const baseURL = "https://dokploy.example.test"

	// Rejected API key should return a clear error.
	if _, err := Fetch(context.Background(), baseURL, "wrong", FetchOptions{HTTPClient: client}); err == nil || !strings.Contains(err.Error(), "rejected") {
		t.Fatalf("expected auth error, got %v", err)
	}

	snap, err := Fetch(context.Background(), baseURL, "secret-key", FetchOptions{HTTPClient: client})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	res, err := Convert(snap, nil, Existing{})
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	if len(res.Apps) != 3 {
		t.Fatalf("expected 3 apps, got %d", len(res.Apps))
	}

	web := res.Apps[0]
	if web.Input.Name != "shop-web" || web.Input.SourceType != store.SourceGit || web.Input.Port != 3000 {
		t.Fatalf("unexpected web app: %+v", web.Input)
	}
	if web.Input.Git.Repository != "https://github.com/acme/shop-web.git" || web.Input.Git.Branch != "main" ||
		web.Input.Git.Builder != store.BuilderDockerfile || web.Input.Git.BuildContext != "apps/web" ||
		web.Input.Git.Dockerfile != "Dockerfile.prod" {
		t.Fatalf("unexpected git config: %+v", web.Input.Git)
	}
	if web.Input.Environment["PUBLIC_URL"] != "https://shop.example.com" ||
		web.Input.Environment["LOG_LEVEL"] != "info" ||
		web.Input.Environment["DATABASE_URL"] != "postgres://shop:pass@shop-db-xyz:5432/shop" {
		t.Fatalf("unexpected web env: %+v", web.Input.Environment)
	}
	if web.Input.MemoryMB != 512 || web.Input.CPULimit != 1.5 {
		t.Fatalf("unexpected limits: mem=%d cpu=%v", web.Input.MemoryMB, web.Input.CPULimit)
	}
	if !slices.Equal(web.Input.Aliases, []string{"shop-web-abc123"}) {
		t.Fatalf("unexpected web aliases: %v", web.Input.Aliases)
	}
	if len(web.Input.Mounts) != 3 {
		t.Fatalf("expected 3 mounts, got %+v", web.Input.Mounts)
	}
	if web.Input.Mounts[2].Type != "file" || web.Input.Mounts[2].Target != "/app/config/app.toml" || web.Input.Mounts[2].Content != "mode = 'prod'\n" {
		t.Fatalf("unexpected file mount: %+v", web.Input.Mounts[2])
	}
	if len(web.Routes) != 2 || web.Routes[0].Hostname != "shop.example.com" || !web.Routes[1].StripPrefix || web.Routes[1].Path != "/v1" {
		t.Fatalf("unexpected routes: %+v", web.Routes)
	}
	if len(web.Redirects) != 1 || web.Redirects[0].Hostname != "www.shop.example.com" || web.Redirects[0].Target != "shop.example.com" {
		t.Fatalf("unexpected redirects: %+v", web.Redirects)
	}

	pg := res.Apps[1]
	if pg.Kind != "postgres" || pg.Input.Name != "shop-db" || pg.Input.Image != "postgres:16-alpine" || pg.Input.Port != 5432 {
		t.Fatalf("unexpected postgres app: %+v", pg)
	}
	if !slices.Equal(pg.Input.Aliases, []string{"shop-db-xyz"}) {
		t.Fatalf("unexpected postgres aliases: %v", pg.Input.Aliases)
	}
	if len(pg.Input.Mounts) != 1 || pg.Input.Mounts[0] != (store.AppMount{Type: "volume", Source: "shop-db-xyz-data", Target: "/var/lib/postgresql/data"}) {
		t.Fatalf("unexpected postgres mounts: %+v", pg.Input.Mounts)
	}
	if len(pg.Input.Ports) != 1 || pg.Input.Ports[0].HostPort != 5433 || pg.Input.Ports[0].ContainerPort != 5432 {
		t.Fatalf("unexpected postgres ports: %+v", pg.Input.Ports)
	}
	if pg.Input.Environment["POSTGRES_DB"] != "shop" || pg.Input.Environment["POSTGRES_PASSWORD"] != "secret" {
		t.Fatalf("unexpected postgres env: %+v", pg.Input.Environment)
	}

	redis := res.Apps[2]
	if redis.Kind != "redis" || !strings.Contains(redis.Input.StartCommand, "--requirepass 'rpass'") {
		t.Fatalf("unexpected redis app: %+v", redis)
	}
	if len(redis.Input.Mounts) != 1 || redis.Input.Mounts[0].Source != "shop-cache-1-data" || redis.Input.Mounts[0].Target != "/data" {
		t.Fatalf("unexpected redis mounts: %+v", redis.Input.Mounts)
	}

	// Ensure the complex path redirect produced a skipped note.
	hasSkippedRedirect := false
	for _, n := range res.Notes {
		if n.App == "shop-web" && n.Kind == compose.Skipped && strings.Contains(n.Text, "regex redirect") {
			hasSkippedRedirect = true
		}
	}
	if !hasSkippedRedirect {
		t.Fatalf("expected skipped note for path regex redirect, got %+v", res.Notes)
	}
}

func TestConvertLegacyProjectAndAllDatabaseEngines(t *testing.T) {
	snap := Snapshot{
		Projects: []Project{
			{
				ProjectID: "p1",
				Name:      "Legacy",
				Applications: []Application{
					{
						Name:        "worker",
						AppName:     "worker-1",
						SourceType:  "docker",
						DockerImage: "ghcr.io/acme/worker:1.2",
						Ports:       []Port{{PublishedPort: 8080, TargetPort: 8080, Protocol: "tcp"}},
					},
					{
						Name:             "docs",
						AppName:          "docs-1",
						SourceType:       "git",
						CustomGitURL:     "https://github.com/acme/docs.git",
						CustomGitBranch:  "main",
						BuildType:        "static",
						PublishDirectory: "dist",
						IsStaticSpa:      true,
					},
				},
				MySQL: []Database{
					{Name: "my", AppName: "my-1", DatabaseName: "app", DatabaseUser: "u", DatabasePassword: "p", DatabaseRootPassword: "rp"},
				},
				MariaDB: []Database{
					{Name: "maria", AppName: "maria-1", DatabaseName: "app", DatabaseUser: "u", DatabasePassword: "p", DatabaseRootPassword: "rp"},
				},
				Mongo: []Database{
					{Name: "mongo", AppName: "mongo-1", DatabaseUser: "root", DatabasePassword: "p"},
				},
			},
		},
	}

	res, err := Convert(snap, nil, Existing{})
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	if len(res.Apps) != 5 {
		t.Fatalf("expected 5 apps, got %d", len(res.Apps))
	}
	if res.Apps[1].Input.Git.Builder != store.BuilderStatic || res.Apps[1].Input.Git.Options.OutputDir != "dist" || !res.Apps[1].Input.Git.Options.SPA {
		t.Fatalf("unexpected static app: %+v", res.Apps[1].Input.Git)
	}
	if res.Apps[2].Input.Image != "mysql:8" || res.Apps[2].Input.Mounts[0].Target != "/var/lib/mysql" {
		t.Fatalf("unexpected mysql: %+v", res.Apps[2].Input)
	}
	if res.Apps[3].Input.Image != "mariadb:11" || res.Apps[3].Input.Mounts[0].Target != "/var/lib/mysql" {
		t.Fatalf("unexpected mariadb: %+v", res.Apps[3].Input)
	}
	if res.Apps[4].Input.Image != "mongo:7" || res.Apps[4].Input.Mounts[0].Target != "/data/db" {
		t.Fatalf("unexpected mongo: %+v", res.Apps[4].Input)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// A redirect must not carry the request, and the API key, to an address nobody checked.
func TestFetchDoesNotFollowRedirects(t *testing.T) {
	var reached atomic.Bool
	inside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached.Store(true)
		_, _ = w.Write([]byte("[]"))
	}))
	defer inside.Close()
	outside := httptest.NewServer(http.RedirectHandler(inside.URL, http.StatusFound))
	defer outside.Close()
	for _, client := range []*http.Client{nil, {}} {
		_, err := Fetch(t.Context(), outside.URL, "key", FetchOptions{HTTPClient: client})
		if err == nil || !strings.Contains(err.Error(), "redirected") || reached.Load() {
			t.Errorf("err = %v, redirect followed = %v", err, reached.Load())
		}
	}
}

func TestConvertPort(t *testing.T) {
	published := []Port{{PublishedPort: 9090, TargetPort: 9090}}
	for _, tc := range []struct {
		domains []Domain
		ports   []Port
		want    int
	}{
		{[]Domain{{Host: "a.test", Port: 80}}, published, 80},
		{[]Domain{{Host: "a.test", Port: 3000}}, published, 3000},
		{[]Domain{{Host: "a.test"}}, published, 9090},
		{nil, nil, 80},
	} {
		snap := Snapshot{Projects: []Project{{Name: "p", Applications: []Application{{ApplicationID: "a", Name: "web", SourceType: "docker", DockerImage: "nginx:1", Domains: tc.domains, Ports: tc.ports}}}}}
		res, err := Convert(snap, nil, Existing{})
		if err != nil || res.Apps[0].Input.Port != tc.want {
			t.Errorf("%+v: port %d, want %d (%v)", tc, res.Apps[0].Input.Port, tc.want, err)
		}
	}
}

func TestConvertSource(t *testing.T) {
	app := func(id, appName, name string) Application {
		return Application{ApplicationID: id, AppName: appName, Name: name, SourceType: "docker", DockerImage: "nginx:1"}
	}
	snap := Snapshot{Projects: []Project{{ProjectID: "p", Environments: []Environment{
		{Name: "production", Applications: []Application{app("1", "x", "web"), app("", "web-abc", "web"), app("1", "x", "web")}},
		{Name: "staging", Applications: []Application{app("2", "", "web")}},
	}}}}
	res, err := Convert(snap, nil, Existing{Names: []string{"web", "front"}, Imported: map[string]string{"dokploy:application:id:1": "front"}})
	if err != nil {
		t.Fatal(err)
	}
	sources, names := map[string]bool{}, []string{}
	for _, a := range res.Apps {
		sources[a.Source] = true
		names = append(names, a.Input.Name)
		if a.Input.ImportSource != a.Source {
			t.Errorf("%s: stored source %q, want %q", a.Input.Name, a.Input.ImportSource, a.Source)
		}
	}
	// The app listed twice is imported once; the others are told apart.
	if len(sources) != 3 || !slices.Equal(names, []string{"front", "web-2", "web-3"}) {
		t.Errorf("names %v, sources %v", names, sources)
	}

	// Without an ID and an appName, "web" could be any workload called so.
	for _, env := range []Environment{
		{Applications: []Application{app("", " ", "web")}},
		{Postgres: []Database{{Name: "web"}}},
	} {
		bad := Snapshot{Projects: []Project{{ProjectID: "p", Environments: []Environment{{Applications: []Application{app("1", "", "a")}}}}, {ProjectID: "q", Environments: []Environment{env}}}}
		if _, err := Convert(bad, nil, Existing{}); err == nil || !strings.Contains(err.Error(), "neither an ID nor an appName") {
			t.Errorf("%+v: %v", env, err)
		}
		if _, err := Convert(bad, []string{"p"}, Existing{}); err != nil {
			t.Errorf("a project left out: %v", err)
		}
	}
}

// Dokyr cannot store these names: only the variable is left out, not its app.
func TestConvertSkipsUnsupportedVariableNames(t *testing.T) {
	snap := Snapshot{Projects: []Project{{Name: "Shop", Applications: []Application{{
		ApplicationID: "a-1", Name: "web", SourceType: "docker", DockerImage: "nginx:1.27",
		Env: "GOOD_1=a\nspring.profile=b\nMY-KEY=c\n1ST=d\nmy/key=e\nES_JAVA_OPTS=-Xms256m -Xmx256m",
	}}}}}
	res, err := Convert(snap, nil, Existing{})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"GOOD_1": "a", "spring.profile": "b", "MY-KEY": "c", "ES_JAVA_OPTS": "-Xms256m -Xmx256m"}
	if env := res.Apps[0].Input.Environment; !maps.Equal(env, want) {
		t.Fatalf("environment = %v", env)
	}
	if len(res.Notes) != 2 || res.Notes[0].Kind != compose.Skipped || res.Notes[1].Kind != compose.Skipped {
		t.Fatalf("notes = %v", res.Notes)
	}
}
