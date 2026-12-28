package gitsource

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"panel/internal/store"
)

// hookGitLab is the part of GitLab's API that webhooks use.
type hookGitLab struct {
	scopes []string
	status int // answer to changes instead of doing them; 0 = do them
	next   int64
	hooks  map[string]map[int64]map[string]any // project → id → settings
	writes int
}

// projectOf is the project of a call; GitLab does not mind the case of its path.
func projectOf(r *http.Request) string { return strings.ToLower(r.PathValue("id")) }

func (g *hookGitLab) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v4/projects", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, []any{}) })
	mux.HandleFunc("GET /api/v4/personal_access_tokens/self", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, map[string]any{"scopes": g.scopes})
	})
	mux.HandleFunc("GET /api/v4/projects/{id}/hooks", func(w http.ResponseWriter, r *http.Request) {
		out := []map[string]any{}
		for id, h := range g.hooks[projectOf(r)] {
			out = append(out, map[string]any{"id": id, "url": h["url"]})
		}
		writeJSON(w, 200, out)
	})
	change := func(do http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			g.writes++
			if g.status != 0 {
				writeJSON(w, g.status, map[string]any{"message": map[string]any{"url": []string{"is blocked"}}})
				return
			}
			do(w, r)
		}
	}
	mux.HandleFunc("POST /api/v4/projects/{id}/hooks", change(func(w http.ResponseWriter, r *http.Request) {
		var h map[string]any
		_ = json.NewDecoder(r.Body).Decode(&h)
		g.next++
		p := projectOf(r)
		if g.hooks[p] == nil {
			g.hooks[p] = map[int64]map[string]any{}
		}
		g.hooks[p][g.next] = h
		writeJSON(w, 201, map[string]any{"id": g.next})
	}))
	one := func(r *http.Request) (map[int64]map[string]any, int64, bool) {
		var id int64
		_, _ = fmt.Sscan(r.PathValue("hook"), &id)
		p := g.hooks[projectOf(r)]
		_, ok := p[id]
		return p, id, ok
	}
	mux.HandleFunc("PUT /api/v4/projects/{id}/hooks/{hook}", change(func(w http.ResponseWriter, r *http.Request) {
		p, id, ok := one(r)
		if !ok {
			writeJSON(w, 404, map[string]string{"message": "404 Not found"})
			return
		}
		var h map[string]any
		_ = json.NewDecoder(r.Body).Decode(&h)
		p[id] = h
		writeJSON(w, 200, map[string]any{"id": id})
	}))
	mux.HandleFunc("DELETE /api/v4/projects/{id}/hooks/{hook}", change(func(w http.ResponseWriter, r *http.Request) {
		p, id, _ := one(r)
		delete(p, id)
		w.WriteHeader(204)
	}))
	return mux
}

func TestSyncWebhooks(t *testing.T) {
	g := &hookGitLab{scopes: []string{"read_api", "read_repository"}, hooks: map[string]map[int64]map[string]any{}}
	srv := httptest.NewTLSServer(g.handler())
	defer srv.Close()
	svc, st := newService(t)
	svc.http = srv.Client()
	ctx := context.Background()
	const origin = "https://panel.example.com"
	sync := func(origin string) {
		t.Helper()
		if err := svc.SyncWebhooks(ctx, origin); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := svc.AddGitLab(ctx, "", srv.URL, "t", true); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "api scope") {
		t.Fatalf("webhooks with a read-only token = %v", err)
	}
	conn, err := svc.AddGitLab(ctx, "", srv.URL, "t", false)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := st.CreateProject(ctx, "Mono", "")
	app := func(name, repo string) store.App {
		t.Helper()
		a, err := st.CreateApp(ctx, p.ID, store.AppInput{Name: name, SourceType: store.SourceGit, Port: 80,
			Git: store.GitSource{ConnectionID: conn.ID, Repository: srv.URL + "/" + repo, Branch: "main", Builder: store.BuilderAuto, Dockerfile: "Dockerfile"}})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	api, web := app("api", "team/mono.git"), app("web", "Team/Mono")

	// Not asked for: GitLab is not touched.
	sync(origin)
	if g.writes != 0 {
		t.Fatalf("%d changes on GitLab without the opt-in", g.writes)
	}

	g.scopes = []string{"api"}
	if conn, err = svc.UpdateGitLab(ctx, conn.ID, "", true); err != nil || !conn.Webhooks {
		t.Fatalf("opt in = %+v, %v", conn, err)
	}
	state := func() []WebhookRepo {
		t.Helper()
		c, err := svc.Get(ctx, conn.ID)
		if err != nil {
			t.Fatal(err)
		}
		return c.WebhookRepos
	}

	// GitLab takes no more for now: nothing is recorded as failed.
	g.status = 429
	sync(origin)
	if s := state(); len(s) != 1 || s[0].Installed || s[0].Error != "" {
		t.Fatalf("after a rate limit = %+v", s)
	}
	g.status, g.writes = 0, 0

	// Two apps on one repository: one webhook, which stays as it is.
	sync(origin)
	sync(origin)
	project := g.hooks["team/mono"]
	if len(g.hooks) != 1 || len(project) != 1 || g.writes != 1 {
		t.Fatalf("webhooks = %v after %d changes", g.hooks, g.writes)
	}
	hooks, _ := st.GitWebhooks(ctx, conn.ID)
	hook, err := svc.GitLabWebhook(ctx, hooks[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	made := project[hooks[0].HookID]
	if made["url"] != origin+GitLabWebhookPath+hooks[0].ID || made["token"] != hook.Secret || len(hook.Secret) != 48 || made["push_events"] != true {
		t.Errorf("webhook on GitLab = %v", made)
	}
	if strings.Contains(hooks[0].Secret, hook.Secret) {
		t.Error("the webhook's secret is stored in the clear")
	}
	if !hook.Covers(srv.URL+"/team/MONO.git") || hook.Covers(srv.URL+"/team/other") || hook.Covers("https://evil.example/team/mono") {
		t.Error("the webhook covers the wrong repositories")
	}

	// The panel moves: the same webhook, told its secret again (GitLab forgets it).
	sync("https://new.example.com")
	made = g.hooks["team/mono"][hooks[0].HookID]
	if len(project) != 1 || made["url"] != "https://new.example.com"+GitLabWebhookPath+hooks[0].ID || made["token"] != hook.Secret {
		t.Errorf("after a change of address = %v", g.hooks)
	}

	// Removed by hand on GitLab: made again when it is next written.
	delete(project, hooks[0].HookID)
	sync(origin)
	if len(project) != 1 {
		t.Errorf("a webhook removed on GitLab did not come back: %v", project)
	}

	// GitLab made it, but the panel did not hear of it: found again by its address.
	hooks, _ = st.GitWebhooks(ctx, conn.ID)
	lost := hooks[0]
	lost.HookID = 0
	if err := st.SaveGitWebhook(ctx, lost); err != nil {
		t.Fatal(err)
	}
	sync(origin)
	if len(project) != 1 {
		t.Errorf("a second webhook was made: %v", project)
	}

	// A failure is shown, not repeated at once, and tried again after a change of settings.
	other := app("other", "team/other")
	for status, want := range map[int]string{403: "Maintainer", 422: "is blocked"} {
		g.status = status
		if _, err := svc.UpdateGitLab(ctx, conn.ID, "", true); err != nil {
			t.Fatal(err)
		}
		g.writes = 0
		sync(origin)
		sync(origin)
		if s := state(); len(s) != 2 || !strings.Contains(s[1].Error, want) || s[1].Installed || g.writes != 1 {
			t.Errorf("%d = %+v after %d changes", status, s, g.writes)
		}
	}
	g.status = 0
	if _, err := svc.UpdateGitLab(ctx, conn.ID, "t2", true); err != nil {
		t.Fatal(err)
	}
	sync(origin)
	if s := state(); !s[1].Installed || s[1].Error != "" || len(g.hooks["team/other"]) != 1 {
		t.Errorf("after the token was replaced = %+v", s)
	}

	// A repository no app deploys from on push any more loses it: the last app decides.
	if err := st.DeleteApp(ctx, api.ID); err != nil {
		t.Fatal(err)
	}
	sync(origin)
	if len(project) != 1 {
		t.Error("the webhook went while an app still needs it")
	}
	if err := st.SetAppPushDeploy(ctx, web.ID, false); err != nil {
		t.Fatal(err)
	}
	sync(origin)
	if len(project) != 0 || len(state()) != 1 {
		t.Errorf("left on GitLab: %v; %+v", project, state())
	}

	// No address GitLab could reach.
	sync("")
	if s := state(); !strings.Contains(s[0].Error, "public address") {
		t.Errorf("without an address = %+v", s)
	}

	// Opting out, or removing the connection, takes them off GitLab.
	if conn, err = svc.UpdateGitLab(ctx, conn.ID, "", false); err != nil || conn.Webhooks || len(conn.WebhookRepos) != 0 || len(g.hooks["team/other"]) != 0 {
		t.Errorf("opt out = %+v, %v, %v", conn, err, g.hooks)
	}
	if _, err := svc.UpdateGitLab(ctx, conn.ID, "", true); err != nil {
		t.Fatal(err)
	}
	sync(origin)
	if err := svc.Delete(ctx, conn.ID); !errors.Is(err, store.ErrConflict) || len(g.hooks["team/other"]) != 1 {
		t.Errorf("delete while in use = %v, %v", err, g.hooks)
	}
	for _, id := range []string{web.ID, other.ID} {
		if err := st.DeleteApp(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.Delete(ctx, conn.ID); err != nil || len(g.hooks["team/other"]) != 0 {
		t.Errorf("delete = %v, %v", err, g.hooks)
	}
}
