package api

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"panel/internal/store"
)

// TestImportCapRover: a dry run creates nothing; the import creates the apps stopped,
// with CapRover's volumes, ports and names; running it again leaves them; with routes,
// each web app gets its domains.
func TestImportCapRover(t *testing.T) {
	e := newEnv(t)
	e.srv.authRate.max = 1000
	e.signIn()
	raw, err := os.ReadFile("../caprover/testdata/config-captain.json")
	if err != nil {
		t.Fatal(err)
	}
	pid := e.must(201, "POST", "/api/projects", map[string]any{"name": "CapRover"})["id"].(string)
	// Straight into the store: the API signs in to a new registry first.
	ghcr, err := e.srv.store.CreateRegistry(context.Background(), "ghcr", store.RegistryCredentials{Server: "ghcr.io", Username: "u", Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/projects/" + pid + "/import/caprover"
	config := json.RawMessage(raw)

	dry := e.must(200, "POST", path, map[string]any{"config": config, "dry_run": true})
	if apps := dry["apps"].([]any); len(apps) != 3 || apps[0].(map[string]any)["status"] != "new" {
		t.Fatalf("dry run = %v", dry)
	}
	if len(e.list("/api/projects/"+pid+"/apps")) != 0 {
		t.Fatal("a dry run created apps")
	}

	// A maintainer cannot: the apps publish ports and answer to other names.
	m := e.join("m@b.co", "maintainer")
	m.must(403, "POST", path, map[string]any{"config": config})

	done := e.must(200, "POST", path, map[string]any{"config": config})
	apps := done["apps"].([]any)
	byName := map[string]map[string]any{}
	for _, a := range apps {
		byName[a.(map[string]any)["name"].(string)] = a.(map[string]any)
	}
	if byName["shop-api"]["registry"] != "ghcr" || byName["shop-db"]["registry"] != nil {
		t.Fatalf("registries: %v / %v", byName["shop-api"]["registry"], byName["shop-db"]["registry"])
	}
	if api := e.must(200, "GET", "/api/apps/"+byName["shop-api"]["id"].(string), nil); api["registry_id"] != ghcr.ID {
		t.Fatalf("shop-api registry = %v", api["registry_id"])
	}
	if byName["shop-db"]["status"] != "created" || len(byName["shop-db"]["routes"].([]any)) != 0 {
		t.Fatalf("import = %v", done)
	}
	db := e.must(200, "GET", "/api/apps/"+byName["shop-db"]["id"].(string), nil)
	if db["desired_state"] != "stopped" || db["strategy"] != "recreate" ||
		db["mounts"].([]any)[0].(map[string]any)["source"] != "captain--shop-db-data" ||
		db["aliases"].([]any)[0] != "srv-captain--shop-db" || db["ports"].([]any)[0].(map[string]any)["host_port"] != float64(2345) {
		t.Fatalf("shop-db = %v", db)
	}

	again := e.must(200, "POST", path, map[string]any{"config": string(raw), "routes": true})
	for _, a := range again["apps"].([]any) {
		a := a.(map[string]any)
		if a["status"] != "exists" {
			t.Fatalf("second run: %s %s", a["name"], a["status"])
		}
		if a["name"] == "shop-api" {
			routes := a["routes"].([]any)
			if len(routes) != 2 || routes[0].(map[string]any)["hostname"] != "shop-api.example.ma" || routes[1].(map[string]any)["status"] != "created" {
				t.Fatalf("routes = %v", routes)
			}
		}
	}
	if got := e.must(200, "POST", path, map[string]any{"config": config, "routes": true}); got["apps"].([]any)[1].(map[string]any)["routes"].([]any)[1].(map[string]any)["status"] != "exists" {
		t.Fatalf("third run = %v", got)
	}
	e.must(422, "POST", path, map[string]any{"config": map[string]any{}})
}
