package api

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"panel/internal/builder"
	"panel/internal/gitsource"
	"panel/internal/secret"
	"panel/internal/store"
)

// fakeBranch is a remote branch: where it is, and what its last push changed.
type fakeBranch struct {
	mu    sync.Mutex
	head  string
	files []string
	err   error
	looks int
}

func (b *fakeBranch) Head(context.Context, store.GitSource, builder.Auth) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.looks++
	return b.head, b.err
}

func (b *fakeBranch) ChangedFiles(context.Context, store.GitSource, builder.Auth, string, string) ([]string, error) {
	if b.files == nil {
		return nil, errors.New("the server does not hand out the old commit")
	}
	return b.files, nil
}

func gitApp(e *env, pid, name string, watch []string) string {
	e.t.Helper()
	return e.must(201, "POST", "/api/projects/"+pid+"/apps", map[string]any{"name": name, "source_type": "git",
		"git_repository": "https://git.example.com/org/mono.git", "git_branch": "main", "port": 80, "watch_paths": watch})["id"].(string)
}

func TestFollowBranches(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	ctx := context.Background()
	pid := e.must(201, "POST", "/api/projects", map[string]any{"name": "Mono"})["id"].(string)
	web := gitApp(e, pid, "web", nil)
	branch := &fakeBranch{head: "c1"}
	f := e.srv.newFollower(branch, time.Minute)
	look := func() {
		t.Helper()
		f.look(ctx)
		e.deployer.Wait()
	}
	deployments := func(id string, want int, what string) {
		t.Helper()
		if got := len(e.list("/api/apps/" + id + "/deployments")); got != want {
			t.Fatalf("%s: %d deployments, want %d", what, got, want)
		}
	}
	commit := func(id string) string {
		t.Helper()
		a, err := e.srv.store.GetApp(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return a.BranchCommit
	}

	// Nobody deployed it yet: it is not looked at.
	look()
	if branch.looks != 0 {
		t.Fatalf("looked at the branch of an app that was never deployed")
	}
	// Deployed once (this panel has no builder, so it fails): the push may be the fix.
	e.must(202, "POST", "/api/apps/"+web+"/deploy", nil)
	e.deployer.Wait()
	look()
	deployments(web, 1, "first look")
	if commit(web) != "c1" {
		t.Fatalf("first look noted %q", commit(web))
	}
	look()
	deployments(web, 1, "nothing pushed")

	branch.head = "c2"
	look()
	deployments(web, 2, "a push")
	if deps := e.list("/api/apps/" + web + "/deployments"); deps[0]["trigger"] != "push" {
		t.Errorf("trigger = %v", deps[0]["trigger"])
	}
	look()
	deployments(web, 2, "the same commit")

	// The repository's webhook tells of the push first, or after: one deployment.
	token := e.must(200, "GET", "/api/apps/"+web+"/deploy-hook", nil)["token"].(string)
	push := func(after string) any {
		_, m := e.hook(token, map[string]string{"X-GitHub-Event": "push"}, `{"ref":"refs/heads/main","after":"`+after+`"}`)
		e.deployer.Wait()
		return m["status"]
	}
	if s := push("c3"); s != "deploying" {
		t.Fatalf("webhook = %v", s)
	}
	branch.head = "c3"
	look()
	deployments(web, 3, "webhook first")
	branch.head = "c4"
	look()
	if s := push("c4"); s != "ignored" {
		t.Errorf("webhook after the look = %v", s)
	}
	deployments(web, 4, "webhook second")

	// Off: nothing. On again: from the branch as it is then.
	e.must(200, "PUT", "/api/apps/"+web+"/push-deploy", map[string]any{"on": false})
	branch.head = "c5"
	look()
	e.must(200, "PUT", "/api/apps/"+web+"/push-deploy", map[string]any{"on": true})
	look()
	deployments(web, 4, "turned off, then on")
	branch.head = "c6"
	look()
	deployments(web, 5, "a push once on again")

	// Another branch: its present commit is not a push.
	e.must(200, "PATCH", "/api/apps/"+web, map[string]any{"git_branch": "next"})
	branch.head = "n1"
	look()
	deployments(web, 5, "after a change of branch")
	branch.head = "n2"
	look()
	deployments(web, 6, "a push to the new branch")

	// A repository that cannot be read is left alone for a while.
	branch.err = errors.New("refused")
	look()
	looks := branch.looks
	look()
	if branch.looks != looks {
		t.Error("a repository that failed was read again at once")
	}
}

func TestFollowWatchPaths(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	ctx := context.Background()
	pid := e.must(201, "POST", "/api/projects", map[string]any{"name": "Mono"})["id"].(string)
	id := gitApp(e, pid, "api", []string{"services/api"})
	e.must(202, "POST", "/api/apps/"+id+"/deploy", nil)
	e.deployer.Wait()
	branch := &fakeBranch{head: "c1"}
	f := e.srv.newFollower(branch, time.Minute)
	f.look(ctx)
	for i, c := range []struct {
		files []string
		want  int
	}{
		{[]string{"services/web/a.ts"}, 1},
		{[]string{"docs/x", "services/api/main.go"}, 2},
		{nil, 3}, // cannot tell what changed
		{[]string{}, 3},
	} {
		branch.head, branch.files = "d"+string(rune('0'+i)), c.files
		f.look(ctx)
		e.deployer.Wait()
		if got := len(e.list("/api/apps/" + id + "/deployments")); got != c.want {
			t.Errorf("push %d (%v): %d deployments, want %d", i, c.files, got, c.want)
		}
	}
}

// An update turns branch following off for the Git apps that were there, once; a stopped app
// is never started by a push.
func TestPrepareFollow(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	ctx := context.Background()
	box, err := secret.LoadOrCreate(filepath.Join(t.TempDir(), "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	e.srv.SetGitSources(gitsource.New(e.srv.store, box))
	pid := e.must(201, "POST", "/api/projects", map[string]any{"name": "Mono"})["id"].(string)
	old := gitApp(e, pid, "old", nil)
	image := e.must(201, "POST", "/api/projects/"+pid+"/apps", map[string]any{"name": "image", "image": "nginx:1", "port": 80})["id"].(string)
	if err := e.srv.PrepareFollow(ctx); err != nil {
		t.Fatal(err)
	}
	fresh := gitApp(e, pid, "fresh", nil)
	if err := e.srv.PrepareFollow(ctx); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]bool{old: false, image: true, fresh: true} {
		if a := e.must(200, "GET", "/api/apps/"+id, nil); a["push_deploy"] != want {
			t.Errorf("%v: push_deploy = %v, want %v", a["name"], a["push_deploy"], want)
		}
	}
}

func TestAppsToFollow(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	ctx, st := context.Background(), e.srv.store
	pid := e.must(201, "POST", "/api/projects", map[string]any{"name": "Shop"})["id"].(string)
	id := e.must(201, "POST", "/api/projects/"+pid+"/apps", map[string]any{"name": "web", "image": "nginx:1", "port": 80})["id"].(string)
	e.must(202, "POST", "/api/apps/"+id+"/deploy", nil)
	e.deployer.Wait()
	// It runs; from now on it is a Git app.
	e.must(200, "PATCH", "/api/apps/"+id, map[string]any{"source_type": "git", "git_repository": "https://git.example.com/org/web.git", "git_branch": "main"})
	followed := func() int {
		t.Helper()
		apps, err := st.AppsToFollow(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return len(apps)
	}
	if n := followed(); n != 1 {
		t.Fatalf("running app: %d followed, want 1", n)
	}
	dep, err := st.CreateDeployment(ctx, id, "manual", "", 80, func(string) string { return "x" })
	if err != nil {
		t.Fatal(err)
	}
	if n := followed(); n != 0 {
		t.Errorf("deploying app: %d followed, want 0", n)
	}
	if err := st.FinishDeployment(ctx, dep.ID, store.DeployFailed, "x"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetAppDesiredState(ctx, id, store.StateStopped); err != nil {
		t.Fatal(err)
	}
	if n := followed(); n != 0 {
		t.Errorf("stopped app: %d followed, want 0", n)
	}
}
