package apps

import (
	"net/url"
	"path"
	"regexp"
	"strings"

	"go.laravel.com/web"

	"app/internal/gitsource"
	"app/internal/store"
)

var (
	appNameRe        = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$`)
	imageRe          = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._/:@-]{0,254}$`)
	branchRe         = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,199}$`)
	repoPathRe       = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,200}$`)
	environmentNamRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

func validRepoPath(p string) bool {
	return repoPathRe.MatchString(p) && !path.IsAbs(p) && p != ".." && !strings.HasPrefix(p, "../")
}

// validGitURL accepts the https URL of a repository, without credentials in it.
func validGitURL(raw string) bool {
	if len(raw) > 500 || strings.ContainsAny(raw, " \t\r\n") {
		return false
	}
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && u.Path != "" && u.Path != "/" &&
		u.RawQuery == "" && u.Fragment == ""
}

func validBuilder(b string) bool {
	switch b {
	case store.BuilderAuto, store.BuilderDockerfile, store.BuilderRailpack,
		store.BuilderNixpacks, store.BuilderBuildpacks, store.BuilderStatic:
		return true
	}
	return false
}

// environmentProblem checks variable names and sizes.
func environmentProblem(env map[string]string) string {
	if len(env) > 500 {
		return "at most 500 environment variables are allowed"
	}
	total := 0
	for key, value := range env {
		total += len(key) + len(value)
		if !environmentNamRe.MatchString(key) || len(key) > 256 || strings.ContainsRune(value, 0) {
			return "environment variable names must contain letters, digits or underscores and cannot start with a digit; values cannot contain NUL"
		}
	}
	if total > 128*1024 {
		return "environment variables must total at most 128 KiB"
	}
	return ""
}

// appProblem says why an app is refused, as the field that holds the fault and the message:
// "" when it is fine. These are the texts the panel has always shown.
func appProblem(in store.AppInput) (field, message string) {
	if err := store.ValidateAppMounts(in.Mounts); err != nil {
		return "mounts", err.Error()
	}
	if err := store.ValidateAppProcesses(in.Processes); err != nil {
		return "processes", err.Error()
	}
	if msg := environmentProblem(in.Environment); msg != "" {
		return "environment", msg
	}
	if err := store.ValidateEnvMeta(in.Environment, in.EnvMeta); err != nil {
		return "environment", err.Error()
	}
	if err := store.ValidateEnvOrder(in.EnvOrder); err != nil {
		return "environment", err.Error()
	}
	g := in.Git
	git := in.SourceType == store.SourceGit
	switch {
	case !appNameRe.MatchString(in.Name):
		return "name", "name must be 1 to 40 lowercase letters, digits or dashes, and not start or end with a dash"
	case in.SourceType != store.SourceImage && !git:
		return "source_type", "source_type must be image or git"
	case !git && (!imageRe.MatchString(in.Image) || strings.Contains(in.Image, "..")):
		return "image", "image must be an image reference like nginx:1.27 or ghcr.io/org/app:tag"
	case git && !validGitURL(g.Repository) && !gitsource.SSHRepo(g.Repository):
		return "git_repo", "git_repository must be the https URL of a repository, like https://github.com/org/app.git, or its SSH URL with a deploy key"
	case git && (!branchRe.MatchString(g.Branch) || strings.Contains(g.Branch, "..") ||
		strings.HasSuffix(g.Branch, "/") || strings.HasSuffix(g.Branch, ".lock")):
		return "git_branch", "git_branch must be a branch name like main or release/2.0"
	case git && !validBuilder(g.Builder):
		return "builder", "builder must be auto, dockerfile, railpack, nixpacks, buildpacks or static"
	case git && (len(g.Options.BuildCommand) > 4096 || strings.ContainsRune(g.Options.BuildCommand, 0)):
		return "build_options", "build_options.build_command must be at most 4096 characters, without NUL"
	case git && g.Options.OutputDir != "" && !validRepoPath(g.Options.OutputDir):
		return "build_options", "build_options.output_dir must be a folder inside the build context, like dist or build/web"
	case git && g.Options.Image != "" && (!imageRe.MatchString(g.Options.Image) || strings.Contains(g.Options.Image, "..")):
		return "build_options", "build_options.image must be an image reference like heroku/builder:24 or node:22-alpine"
	case git && !validWatchPaths(in.WatchPaths):
		return "watch_paths", "watch_paths takes up to 50 patterns of paths inside the repository, like services/api/** or *.md, each at most 200 characters"
	case git && g.BuildContext != "" && !validRepoPath(g.BuildContext):
		return "build_context", "build_context must be a folder inside the repository, like . or services/api"
	case git && !validRepoPath(g.Dockerfile):
		return "dockerfile_path", "dockerfile_path must be a file inside the build context, like Dockerfile"
	case len(in.StartCommand) > 4096 || strings.ContainsRune(in.StartCommand, 0):
		return "start_command", "start_command must be at most 4096 characters, without NUL"
	case in.Port < 1 || in.Port > 65535:
		return "port", "port must be between 1 and 65535"
	case in.CPULimit < 0 || in.CPULimit > 256:
		return "cpu_limit", "cpu_limit must be between 0 (unlimited) and 256 cores"
	case in.MemoryMB < 0 || (in.MemoryMB > 0 && in.MemoryMB < 6):
		return "memory_mb", "memory_limit_mb must be 0 (unlimited) or at least 6"
	}
	return "", ""
}

// withGitDefaults fills what a Git app leaves blank: the builder, the branch and the Dockerfile.
func withGitDefaults(in *store.AppInput) {
	if in.SourceType != store.SourceGit {
		return
	}
	if in.Git.Builder == "" {
		in.Git.Builder = store.BuilderAuto
	}
	if in.Git.Branch == "" {
		in.Git.Branch = "main"
	}
	if in.Git.Dockerfile == "" {
		in.Git.Dockerfile = "Dockerfile"
	}
}

// invalidApp answers with appProblem's message, nil when the app is fine.
func invalidApp(in store.AppInput) *web.Response {
	withGitDefaults(&in)
	if field, message := appProblem(in); message != "" {
		return web.Invalid(field, message)
	}
	return nil
}
