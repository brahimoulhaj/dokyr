package builder

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"panel/internal/store"
)

// Head returns the commit src.Branch is on now, without downloading anything.
func (l *Local) Head(ctx context.Context, src store.GitSource, auth Auth) (string, error) {
	tmp, err := os.MkdirTemp("", "branch-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	ref := "refs/heads/" + src.Branch
	var head string
	if err := l.remote(ctx, src.Repository, auth, filepath.Join(tmp, "repo"), func(s string) {
		if sha, name, ok := strings.Cut(s, "\t"); ok && name == ref && shaRe.MatchString(sha) {
			head = sha
		}
	}, "ls-remote", "--", src.Repository, ref); err != nil {
		return "", err
	}
	if head == "" {
		return "", fmt.Errorf("git ls-remote: the repository has no branch %s", src.Branch)
	}
	return head, nil
}

// ChangedFiles lists the paths that differ between two commits of the repository. Only the
// commits and their folders are downloaded, not the files.
func (l *Local) ChangedFiles(ctx context.Context, src store.GitSource, auth Auth, from, to string) ([]string, error) {
	if !shaRe.MatchString(from) || !shaRe.MatchString(to) {
		return nil, fmt.Errorf("cannot compare %q with %q: not full commit ids", from, to)
	}
	tmp, err := os.MkdirTemp("", "branch-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	dir := filepath.Join(tmp, "repo")
	if err := run(ctx, nil, os.Environ(), l.git(), "init", "--quiet", "--bare", dir); err != nil {
		return nil, fmt.Errorf("git init: %w", err)
	}
	if err := l.remote(ctx, src.Repository, auth, dir, nil, "--git-dir="+dir, "fetch", "--depth", "1", "--no-tags", "--filter=blob:none",
		"--", src.Repository, from, to); err != nil {
		return nil, err
	}
	out, err := exec.CommandContext(ctx, l.git(), "--git-dir="+dir, "diff", "--name-only", "--no-renames", "-z", from, to).Output()
	if err != nil {
		return nil, fmt.Errorf("git diff: %w", err)
	}
	return strings.FieldsFunc(string(out), func(r rune) bool { return r == 0 }), nil
}
