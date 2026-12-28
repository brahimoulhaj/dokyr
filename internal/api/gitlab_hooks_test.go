package api

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"panel/internal/gitsource"
	"panel/internal/secret"
	"panel/internal/store"
)

// A webhook the panel made in a GitLab project: its secret is checked, and a push deploys
// the apps of the connection on that repository and branch.
func TestGitLabHook(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	ctx, st := context.Background(), e.srv.store
	box, err := secret.LoadOrCreate(filepath.Join(t.TempDir(), "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	e.srv.SetGitSources(gitsource.New(st, box))
	seal := func(v string) string {
		t.Helper()
		s, err := box.Encrypt([]byte(v))
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	// Under a path, as some self-hosted GitLabs are.
	const base = "https://git.example.com/gitlab"
	conn, err := st.CreateGitConnection(ctx, store.GitTypeGitLab, "gl", base, seal(`{"token":"t","webhooks":true}`))
	if err != nil {
		t.Fatal(err)
	}
	hook, err := st.CreateGitWebhook(ctx, conn.ID, "team/mono", seal("s3cret"))
	if err != nil {
		t.Fatal(err)
	}
	hook.HookID = 7
	if err := st.SaveGitWebhook(ctx, hook); err != nil {
		t.Fatal(err)
	}
	pid := e.must(201, "POST", "/api/projects", map[string]any{"name": "Mono"})["id"].(string)
	ids := map[string]string{}
	for name, c := range map[string]struct {
		repo, branch string
		watch        []string
	}{
		"web":   {"team/Mono.git", "main", nil},
		"api":   {"team/mono", "main", []string{"services/api"}},
		"next":  {"team/mono", "next", nil},
		"off":   {"team/mono", "main", nil},
		"other": {"team/other", "main", nil},
	} {
		ids[name] = e.must(201, "POST", "/api/projects/"+pid+"/apps", map[string]any{"name": name, "source_type": "git", "git_source_id": conn.ID,
			"git_repository": base + "/" + c.repo, "git_branch": c.branch, "port": 80, "watch_paths": c.watch})["id"].(string)
	}
	e.must(200, "PUT", "/api/apps/"+ids["off"]+"/push-deploy", map[string]any{"on": false})

	post := func(id, token, event, body string) (int, map[string]any) {
		t.Helper()
		req, _ := http.NewRequest("POST", e.url+"/api/hooks/gitlab/"+id, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Gitlab-Event", event)
		if token != "" {
			req.Header.Set("X-Gitlab-Token", token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var m map[string]any
		_ = json.NewDecoder(res.Body).Decode(&m)
		return res.StatusCode, m
	}
	reported := func(app string) bool {
		t.Helper()
		f, err := e.srv.pushReported(ctx)
		if err != nil {
			t.Fatal(err)
		}
		a, err := st.GetApp(ctx, ids[app])
		if err != nil {
			t.Fatal(err)
		}
		return f(a)
	}
	push := `{"ref":"refs/heads/main","after":"c0ffee","project":{"path_with_namespace":"team/mono"},"total_commits_count":1,"commits":[{"modified":["services/web/a.ts"]}]}`

	for name, c := range map[string][2]string{"no secret": {hook.ID, ""}, "wrong secret": {hook.ID, "guess"}, "unknown webhook": {"nope", "s3cret"}} {
		if code, _ := post(c[0], c[1], "Push Hook", push); code != 401 {
			t.Errorf("%s = %d, want 401", name, code)
		}
	}
	if reported("web") {
		t.Error("a webhook that never reached the panel counts as reporting")
	}
	if code, m := post(hook.ID, "s3cret", "Tag Push Hook", `{"ref":"refs/tags/v1"}`); code != 200 || m["status"] != "ignored" {
		t.Errorf("tag push = %d %v", code, m)
	}
	code, got := post(hook.ID, "s3cret", "Push Hook", push)
	e.deployer.Wait()
	deployed, ignored := got["deployed"].([]any), got["ignored"].(map[string]any)
	if code != 202 || len(deployed) != 1 || deployed[0] != "web" || len(ignored) != 2 || ignored["off"] != "deploy on push is off" || !strings.Contains(ignored["api"].(string), "watch paths") {
		t.Fatalf("push = %d %v", code, got)
	}
	if !reported("web") || reported("other") {
		t.Error("after a delivery, its repository's pushes are reported, and only those")
	}
	// Turned off while GitLab did not answer: the webhook is still there, and is refused.
	defer func() {
		if err := st.SetGitConnectionSecret(ctx, conn.ID, seal(`{"token":"t"}`)); err != nil {
			t.Fatal(err)
		}
		if code, _ := post(hook.ID, "s3cret", "Push Hook", push); code != 401 {
			t.Errorf("push after webhooks were turned off = %d, want 401", code)
		}
	}()
	src := e.list("/api/git-sources")[0]
	repos := src["webhook_repos"].([]any)
	if src["webhooks"] != true || len(repos) != 1 || repos[0].(map[string]any)["last_delivery_at"] == nil {
		t.Errorf("connection = %v", src)
	}
	if raw, _ := json.Marshal(src); strings.Contains(string(raw), "s3cret") {
		t.Error("the webhook's secret is in the answer")
	}
}

// A push that changes nothing for an app must not hide an earlier one whose delivery was
// lost: the branch is then looked at from the last commit that was dealt with.
func TestIgnoredPushKeepsLostOne(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	ctx := context.Background()
	pid := e.must(201, "POST", "/api/projects", map[string]any{"name": "Mono"})["id"].(string)
	aid := gitApp(e, pid, "api", []string{"services/api"})
	hook := e.must(200, "GET", "/api/apps/"+aid+"/deploy-hook", nil)["token"].(string)
	push := func(before, after string) {
		t.Helper()
		req, _ := http.NewRequest("POST", e.url+"/api/hooks/deploy/"+hook, strings.NewReader(
			`{"ref":"refs/heads/main","before":"`+before+`","after":"`+after+`","commits":[{"modified":["README.md"]}]}`))
		req.Header.Set("X-GitHub-Event", "push")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("push = %d", res.StatusCode)
		}
	}
	at := func(want, what string) {
		t.Helper()
		if a, err := e.srv.store.GetApp(ctx, aid); err != nil || a.BranchCommit != want {
			t.Errorf("%s: at %q, %v; want %q", what, a.BranchCommit, err, want)
		}
	}
	push("c0", "c1")
	at("c1", "the first push seen")
	push("c1", "c2")
	at("c2", "the next one")
	push("c3", "c4") // c2..c3 was never reported
	at("c2", "after a gap")
}

// Webhooks need an address GitLab reaches, and an admin.
func TestGitLabWebhookSettings(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	ctx := context.Background()
	box, err := secret.LoadOrCreate(filepath.Join(t.TempDir(), "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	e.srv.SetGitSources(gitsource.New(e.srv.store, box))
	for public, want := range map[string]string{
		"": "", "http://localhost:5173": "", "http://127.0.0.1:8080": "", "http://[::1]:8080": "",
		"http://203.0.113.10:8080": "http://203.0.113.10:8080", "https://panel.example.com/": "https://panel.example.com",
	} {
		e.srv.SetAuthPublicURL(public)
		if got, err := e.srv.panelOrigin(ctx); err != nil || got != want {
			t.Errorf("origin of %q = %q, %v; want %q", public, got, err, want)
		}
	}
	e.srv.SetAuthPublicURL("http://localhost:5173")
	m := e.must(422, "POST", "/api/git-sources/gitlab", map[string]any{"token": "x", "webhooks": true})
	if raw, _ := json.Marshal(m); !strings.Contains(string(raw), "public address") {
		t.Errorf("without an address = %s", raw)
	}
	if err := e.srv.store.SetSetting(ctx, store.SettingPanelDomain, "ops.example.com"); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.srv.panelOrigin(ctx); got != "https://ops.example.com" {
		t.Errorf("origin with a domain = %q", got)
	}
	key := e.must(201, "POST", "/api/git-sources/deploy-key", map[string]any{"name": "k"})["id"].(string)
	e.must(422, "PUT", "/api/git-sources/"+key+"/gitlab", map[string]any{"webhooks": true})
	maint := e.join("maint@b.co", "maintainer")
	maint.must(403, "PUT", "/api/git-sources/"+key+"/gitlab", map[string]any{"webhooks": false})
	e.must(404, "PUT", "/api/git-sources/nope/gitlab", map[string]any{"webhooks": false})
}

// KeepWebhooks acts on a change without waiting for its interval.
func TestKeepWebhooks(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	st := e.srv.store
	box, err := secret.LoadOrCreate(filepath.Join(t.TempDir(), "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	e.srv.SetGitSources(gitsource.New(st, box))
	sealed, _ := box.Encrypt([]byte(`{"token":"t","webhooks":true}`))
	ctx, stop := context.WithCancel(context.Background())
	conn, err := st.CreateGitConnection(ctx, store.GitTypeGitLab, "gl", "https://gitlab.example", sealed)
	if err != nil {
		t.Fatal(err)
	}
	pid := e.must(201, "POST", "/api/projects", map[string]any{"name": "Mono"})["id"].(string)
	done := make(chan struct{})
	go func() { defer close(done); e.srv.KeepWebhooks(ctx, time.Hour) }()
	defer func() { stop(); <-done }()
	time.Sleep(50 * time.Millisecond) // past its first round
	// The panel has no address, so GitLab is not called: the webhook says why.
	e.must(201, "POST", "/api/projects/"+pid+"/apps", map[string]any{"name": "web", "source_type": "git", "git_source_id": conn.ID,
		"git_repository": "https://gitlab.example/team/web", "git_branch": "main", "port": 80})
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		hooks, _ := st.GitWebhooks(ctx, conn.ID)
		if len(hooks) == 1 && strings.Contains(hooks[0].Error, "public address") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("webhooks = %+v", hooks)
		}
	}
}
