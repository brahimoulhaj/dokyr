package dokploy

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"panel/internal/store"
)

const wordpressFile = `services:
  wordpress:
    image: wordpress:6
    environment: {WORDPRESS_DB_HOST: "db:3306", WORDPRESS_DB_PASSWORD: "${PASS}"}
    volumes: ["wp:/var/www/html"]
  db:
    image: mysql:8
    networks: [dokploy-network]
    volumes: ["db:/var/lib/mysql"]
volumes: {wp: {}, db: {}}
`

func dokployWithStacks(t *testing.T) *http.Client {
	t.Helper()
	stacks := map[string]map[string]any{
		"c-wp": {"composeId": "c-wp", "name": "WordPress", "appName": "wordpress-x1", "sourceType": "raw", "composeType": "docker-compose",
			"composeFile": wordpressFile, "env": "PASS=${{project.SECRET}}", "serverId": nil,
			"domains": []map[string]any{
				{"host": "Blog.example.com", "port": 80, "https": true, "serviceName": "wordpress", "enabled": true},
				{"host": "off.example.com", "port": 80, "serviceName": "wordpress", "enabled": false},
				{"host": "gone.example.com", "port": 80, "serviceName": "old"},
			}},
		"c-git":  {"composeId": "c-git", "name": "monitoring", "appName": "mon-x2", "sourceType": "github", "composeType": "stack", "composePath": "./deploy/stack.yml", "domains": []any{}},
		"c-lost": {"composeId": "c-lost", "name": "lost", "appName": "lost-x3", "sourceType": "git"},
	}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("composeId")
		switch r.URL.Path {
		case "/api/project.all":
			var list []map[string]any
			for _, id := range []string{"c-wp", "c-git", "c-lost"} {
				list = append(list, map[string]any{"composeId": id, "name": stacks[id]["name"]})
			}
			_ = json.NewEncoder(w).Encode([]map[string]any{{"projectId": "p", "name": "Common", "env": "SECRET=hush", "environments": []map[string]any{{"name": "production", "compose": list}}}})
		case "/api/compose.one":
			_ = json.NewEncoder(w).Encode(stacks[id])
		case "/api/compose.getConvertedCompose":
			switch id {
			case "c-wp":
				http.Error(w, "no right to create", http.StatusForbidden) // its own file is enough
			case "c-git":
				_ = json.NewEncoder(w).Encode("services:\n  grafana:\n    image: grafana/grafana\n    volumes: ['./conf:/etc/grafana']\n")
			default:
				_, _ = w.Write([]byte("null"))
			}
		default:
			http.NotFound(w, r)
		}
	})
	return &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Result(), nil
	})}
}

func TestImportStacks(t *testing.T) {
	client := dokployWithStacks(t)
	load := func(have Existing, sources ...string) Result {
		t.Helper()
		snap, err := Fetch(context.Background(), "https://dokploy.example.test", "k", FetchOptions{HTTPClient: client, Sources: sources})
		if err != nil {
			t.Fatal(err)
		}
		res, err := Convert(snap.Only(sources), nil, have)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	res := load(Existing{})
	var notes []string
	for _, n := range res.Notes {
		notes = append(notes, n.App+" "+n.Kind+": "+n.Text)
	}
	all := strings.Join(notes, "\n")
	if len(res.Apps) != 3 {
		t.Fatalf("%d apps\n%s", len(res.Apps), all)
	}
	wp, db, grafana := res.Apps[0], res.Apps[1], res.Apps[2]
	if wp.Kind != "compose" || wp.Input.Name != "wordpress" || wp.Service != "wordpress-x1" || wp.Source != "dokploy:compose:id:c-wp:service:wordpress" || !wp.Web {
		t.Fatalf("wordpress = %+v", wp)
	}
	if e := wp.Input.Environment; e["WORDPRESS_DB_HOST"] != "wordpress-x1-db:3306" || e["WORDPRESS_DB_PASSWORD"] != "hush" {
		t.Fatalf("wordpress environment = %v", e)
	}
	if len(wp.Routes) != 1 || wp.Routes[0] != (Route{Hostname: "blog.example.com", Path: "/", TLSMode: store.TLSAuto}) || wp.Input.Port != 80 {
		t.Fatalf("wordpress routes = %+v", wp.Routes)
	}
	if db.Input.Name != "wordpress-db" || db.Input.Mounts[0].Source != "wordpress-x1_db" || !slices.Equal(db.Input.Aliases, []string{"wordpress-x1-db", "wordpress-x1-db-1"}) {
		t.Fatalf("db = %+v", db.Input)
	}
	if grafana.Input.Name != "monitoring" || grafana.Service != "mon-x2_grafana" || grafana.Input.Mounts[0].Source != "/etc/dokploy/compose/mon-x2/code/deploy/conf" {
		t.Fatalf("grafana = %+v", grafana)
	}
	for _, want := range []string{"lost skipped: Compose stack not imported: Dokploy has no copy", "off.example.com is turned off", "gone.example.com names the service", "reach it as db must use wordpress-x1-db"} {
		if !strings.Contains(all, want) {
			t.Errorf("notes lack %q:\n%s", want, all)
		}
	}
	if strings.Contains(all, "hush") {
		t.Errorf("notes show a secret:\n%s", all)
	}

	// One service of a stack alone: it still finds the other, and keeps the name it has.
	one := load(Existing{Names: []string{"blog-db"}, Imported: map[string]string{db.Source: "blog-db"}}, wp.Source)
	if len(one.Apps) != 1 || one.Apps[0].Input.Name != "wordpress" || one.Apps[0].Input.Environment["WORDPRESS_DB_HOST"] != "wordpress-x1-db:3306" {
		t.Fatalf("one service = %+v", one.Apps)
	}
	for _, n := range one.Notes {
		if n.App == "blog-db" {
			t.Errorf("a note about a service not asked for: %+v", n)
		}
	}
}
