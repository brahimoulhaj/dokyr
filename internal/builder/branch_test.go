package builder

import (
	"context"
	"encoding/pem"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"panel/internal/store"
)

// A branch is read, and two of its commits compared, over https with the real git.
func TestHeadAndChangedFiles(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	root, work := t.TempDir(), t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(git, append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = work
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	commit := func(files ...string) string {
		t.Helper()
		for _, f := range files {
			p := filepath.Join(work, f)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			old, _ := os.ReadFile(p)
			if err := os.WriteFile(p, append(old, 'x'), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		run("add", "-A")
		run("commit", "-qm", "c")
		run("push", "-q", filepath.Join(root, "app.git"), "HEAD:main")
		return run("rev-parse", "HEAD")
	}
	run("init", "-q", "--bare", filepath.Join(root, "app.git"))
	run("--git-dir="+filepath.Join(root, "app.git"), "config", "uploadpack.allowFilter", "true")
	run("init", "-q")
	first := commit("README.md", "services/api/main.go")

	srv := httptest.NewTLSServer(&cgi.Handler{Path: git, Args: []string{"http-backend"},
		Env: []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1"}, InheritEnv: []string{"PATH"}})
	defer srv.Close()
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_SSL_CAINFO", ca)

	ctx, l := context.Background(), &Local{}
	src := store.GitSource{Repository: srv.URL + "/app.git", Branch: "main"}
	if head, err := l.Head(ctx, src, Auth{}); err != nil || head != first {
		t.Fatalf("Head = %q, %v; want %s", head, err, first)
	}
	commit("services/web/é b.ts")
	last := commit("services/api/main.go")
	if head, err := l.Head(ctx, src, Auth{}); err != nil || head != last {
		t.Fatalf("Head after a push = %q, %v; want %s", head, err, last)
	}
	files, err := l.ChangedFiles(ctx, src, Auth{}, first, last)
	if want := []string{"services/api/main.go", "services/web/é b.ts"}; err != nil || !slices.Equal(files, want) {
		t.Errorf("ChangedFiles = %q, %v; want %q", files, err, want)
	}

	src.Branch = "missing"
	if _, err := l.Head(ctx, src, Auth{}); err == nil || !strings.Contains(err.Error(), "no branch missing") {
		t.Errorf("a missing branch = %v", err)
	}
	if _, err := l.ChangedFiles(ctx, src, Auth{}, "--upload-pack=x", last); err == nil {
		t.Error("an option passed as a commit was accepted")
	}
}
