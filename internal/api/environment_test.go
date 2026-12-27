package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"panel/internal/store"
	"strings"
	"testing"
)

func TestEnvironmentValidation(t *testing.T) {
	for _, tc := range []struct {
		key, value string
		valid      bool
	}{
		{"APP_ENV", "production", true}, {"EMPTY", "", true}, {"1INVALID", "v", false}, {"BAD=KEY", "v", false}, {"BAD", "a\x00b", false},
		{"cluster.routing.allocation.disk.watermark.low", "512mb", true}, {"xpack.security.http.ssl.enabled", "false", true},
		{"with-dash", "v", true}, {"ES_JAVA_OPTS", "-Xms256m -Xmx256m", true}, {"_", "v", true}, {strings.Repeat("a", 256), "v", true},
		{"", "v", false}, {" ", "v", false}, {"A B", "v", false}, {"A\x00B", "v", false}, {"A\nB", "v", false}, {"A\n", "v", false}, {"A\rB", "v", false},
		{"A\tB", "v", false}, {"A\x1bB", "v", false}, {"A\x7fB", "v", false}, {".hidden", "v", false}, {"..", "v", false}, {"-e", "v", false},
		{"a/../b", "v", false}, {"a/b", "v", false}, {"a,src=/etc/passwd", "v", false}, {"$(id)", "v", false}, {"a$b", "v", false}, {"a`id`", "v", false},
		{"a;b", "v", false}, {"a'b", "v", false}, {`a"b`, "v", false}, {`a\b`, "v", false}, {"a{b}", "v", false}, {"é", "v", false}, {strings.Repeat("a", 257), "v", false},
	} {
		in := store.AppInput{Name: "web", SourceType: "image", Image: "nginx:latest", Port: 80, Environment: map[string]string{tc.key: tc.value}}
		if validApp(httptest.NewRecorder(), in) != tc.valid {
			t.Errorf("unexpected validation for %q", tc.key)
		}
	}
	original := store.AppInput{Environment: map[string]string{"KEEP": "value"}}
	if (appFields{}).apply(original).Environment["KEEP"] != "value" {
		t.Fatal("omitted environment must be preserved")
	}
	empty := map[string]string{}
	if len((appFields{Environment: &empty}).apply(original).Environment) != 0 {
		t.Fatal("empty environment must clear variables")
	}
}

// The API never returns a secret's value: not on create, update, get or the project's list.
func TestEnvironmentSecretsNotReturned(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	pid := e.must(201, "POST", "/api/projects", map[string]any{"name": "Shop"})["id"].(string)
	check := func(what string, got any, wantEnv, wantMeta string) {
		t.Helper()
		raw, _ := json.Marshal(got)
		if strings.Contains(string(raw), "t0p-s3cret") || strings.Contains(string(raw), "r0tated") {
			t.Errorf("%s returns the secret: %s", what, raw)
		}
		if wantEnv == "" {
			return
		}
		m := got.(map[string]any)
		env, _ := json.Marshal(m["environment"])
		meta, _ := json.Marshal(m["environment_meta"])
		if string(env) != wantEnv || string(meta) != wantMeta {
			t.Errorf("%s: environment %s, meta %s", what, env, meta)
		}
	}
	secret := func(scope string) map[string]any { return map[string]any{"scope": scope, "secret": true} }
	a := e.must(201, "POST", "/api/projects/"+pid+"/apps", map[string]any{"name": "web", "image": "nginx:1", "port": 80,
		"environment":      map[string]string{"APP_ENV": "production", "TOKEN": "t0p-s3cret", "NODE_VERSION": "22"},
		"environment_meta": map[string]any{"TOKEN": secret("both"), "NODE_VERSION": map[string]any{"scope": "build"}}})
	id := a["id"].(string)
	env := `{"APP_ENV":"production","NODE_VERSION":"22"}`
	meta := `{"NODE_VERSION":{"scope":"build","secret":false},"TOKEN":{"scope":"both","secret":true}}`
	check("create", a, env, meta)
	check("get", e.must(200, "GET", "/api/apps/"+id, nil), env, meta)
	check("list", e.list("/api/projects/"+pid+"/apps"), "", "")

	// What the UI sends back: the secret by name only. Its value stays.
	built := `{"TOKEN":{"scope":"build","secret":true}}`
	check("update", e.must(200, "PATCH", "/api/apps/"+id, map[string]any{
		"environment": map[string]string{"APP_ENV": "staging"}, "environment_meta": map[string]any{"TOKEN": secret("build")}}),
		`{"APP_ENV":"staging"}`, built)
	// Unmarking it without a new value is refused, so the old value is never shown.
	e.must(422, "PATCH", "/api/apps/"+id, map[string]any{
		"environment": map[string]string{"APP_ENV": "staging"}, "environment_meta": map[string]any{"TOKEN": map[string]any{"scope": "build"}}})
	// A client from before the flags sends values alone: the secret it cannot see stays.
	check("old client", e.must(200, "PATCH", "/api/apps/"+id, map[string]any{"environment": map[string]string{"APP_ENV": "dev"}}),
		`{"APP_ENV":"dev"}`, built)
	check("rotate", e.must(200, "PATCH", "/api/apps/"+id, map[string]any{
		"environment": map[string]string{"APP_ENV": "dev", "TOKEN": "r0tated"}, "environment_meta": map[string]any{"TOKEN": secret("build")}}),
		`{"APP_ENV":"dev"}`, built)
	if app, err := e.srv.store.GetApp(context.Background(), id); err != nil || app.Environment["TOKEN"] != "r0tated" {
		t.Errorf("stored secret = %q, %v", app.Environment["TOKEN"], err)
	}
}

// elasticsearchEnv is the environment of an Elasticsearch service: settings are named with
// dots, and a value holds a space and leading dashes.
var elasticsearchEnv = map[string]string{
	"cluster.routing.allocation.disk.threshold_enabled":     "true",
	"cluster.routing.allocation.disk.watermark.low":         "512mb",
	"cluster.routing.allocation.disk.watermark.high":        "256mb",
	"cluster.routing.allocation.disk.watermark.flood_stage": "128mb",
	"discovery.type":         "single-node",
	"ES_JAVA_OPTS":           "-Xms256m -Xmx256m",
	"xpack.security.enabled": "false",
}

const elasticsearchCompose = `services:
  temporal-elasticsearch:
    container_name: temporal-elasticsearch
    image: elasticsearch:7.17.27
    environment:
      - cluster.routing.allocation.disk.threshold_enabled=true
      - cluster.routing.allocation.disk.watermark.low=512mb
      - cluster.routing.allocation.disk.watermark.high=256mb
      - cluster.routing.allocation.disk.watermark.flood_stage=128mb
      - discovery.type=single-node
      - ES_JAVA_OPTS=-Xms256m -Xmx256m
      - xpack.security.enabled=false
    networks:
      - shared-network
    volumes:
      - temporal-es-data:/var/lib/elasticsearch/data
volumes:
  temporal-es-data:
networks:
  shared-network:
`

// Names with dots are saved as they are by every way in: an app, a project's shared
// variables and a Compose import.
func TestDottedEnvironmentNames(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	pid := e.must(201, "POST", "/api/projects", map[string]any{"name": "Temporal"})["id"].(string)
	check := func(what string, got any) {
		t.Helper()
		env, _ := got.(map[string]any)
		if len(env) != len(elasticsearchEnv) {
			t.Errorf("%s: %d variables, want %d: %v", what, len(env), len(elasticsearchEnv), env)
		}
		for name, value := range elasticsearchEnv {
			if env[name] != value {
				t.Errorf("%s: %s = %v, want %q", what, name, env[name], value)
			}
		}
	}

	a := e.must(201, "POST", "/api/projects/"+pid+"/apps", map[string]any{"name": "es", "image": "elasticsearch:7.17.27", "port": 9200, "environment": elasticsearchEnv})
	check("created app", a["environment"])
	path := "/api/apps/" + a["id"].(string)
	check("saved app", e.must(200, "PATCH", path, map[string]any{"environment": elasticsearchEnv})["environment"])
	check("read app", e.must(200, "GET", path, nil)["environment"])

	// Flags and order go by the same names.
	a = e.must(200, "PATCH", path, map[string]any{"environment": elasticsearchEnv,
		"environment_meta":  map[string]any{"discovery.type": map[string]any{"scope": "runtime", "secret": true}},
		"environment_order": []string{"# node", "xpack.security.enabled", "discovery.type"}})
	if _, shown := a["environment"].(map[string]any)["discovery.type"]; shown {
		t.Error("a secret with a dotted name was returned")
	}
	if order := a["environment_order"].([]any); len(order) != len(elasticsearchEnv)+1 || order[1] != "xpack.security.enabled" || order[2] != "discovery.type" {
		t.Errorf("order = %v", order)
	}

	check("project", e.must(200, "PUT", "/api/projects/"+pid+"/environment", map[string]any{"environment": elasticsearchEnv})["environment"])

	out := e.must(201, "POST", "/api/projects/"+pid+"/compose", map[string]any{"compose": elasticsearchCompose})
	id := out["apps"].([]any)[0].(map[string]any)["id"].(string)
	check("Compose import", e.must(200, "GET", "/api/apps/"+id, nil)["environment"])

	refused := e.must(422, "PATCH", path, map[string]any{"environment": map[string]string{"bad\nname": "x"}})
	msg := refused["error"].(map[string]any)["message"].(string)
	if !strings.Contains(msg, `"bad\nname"`) {
		t.Errorf("the message does not name the variable: %s", msg)
	}
}
