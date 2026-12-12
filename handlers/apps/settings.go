package apps

import (
	"errors"
	"net/http"
	"net/url"
	"path"
	"strings"

	"go.laravel.com/validation"
	"go.laravel.com/web"

	"app/internal/gitsource"
	"app/internal/store"
	"app/services"
)

func settingsRedirect(r *web.Request, app store.App) *web.Response {
	q := url.Values{"tab": {"settings"}}
	switch section := r.URL.Query().Get("section"); section {
	case "source", "resources", "environment", "volumes", "processes", "health", "webhook":
		q.Set("section", section)
	}
	return web.Redirect(appURL(app) + "?" + q.Encode())
}

func setOptionalString(dst *string, field validation.Sometimes[*string]) {
	if value, ok := field.Get(); ok {
		*dst = ""
		if value != nil {
			*dst = strings.TrimSpace(*value)
		}
	}
}

// applySource copies the source fields a request carries onto in, and reports whether it carried any.
func applySource(f UpdateInput, in *store.AppInput) bool {
	_, registryChanged := f.RegistryID.Get()
	_, connectionChanged := f.GitSourceID.Get()
	_, contextChanged := f.BuildContext.Get()
	_, dockerfileChanged := f.Dockerfile.Get()
	if f.SourceType == nil && f.Image == nil && f.GitRepo == nil && f.GitBranch == nil && f.Builder == nil &&
		!registryChanged && !connectionChanged && !contextChanged && !dockerfileChanged && f.BuildOptions == nil {
		return false
	}
	for _, field := range []struct{ to, from *string }{
		{&in.SourceType, f.SourceType}, {&in.Image, f.Image},
		{&in.Git.Repository, f.GitRepo}, {&in.Git.Branch, f.GitBranch}, {&in.Git.Builder, f.Builder},
	} {
		if field.from != nil {
			*field.to = strings.TrimSpace(*field.from)
		}
	}
	setOptionalString(&in.RegistryID, f.RegistryID)
	setOptionalString(&in.Git.ConnectionID, f.GitSourceID)
	setOptionalString(&in.Git.BuildContext, f.BuildContext)
	setOptionalString(&in.Git.Dockerfile, f.Dockerfile)
	if f.BuildOptions != nil {
		in.Git.Options = *f.BuildOptions
	}

	return true
}

func updateSource(r *web.Request, f UpdateInput, in *store.AppInput) *web.Response {
	if !applySource(f, in) {
		return nil
	}
	st := services.Store(r)
	switch in.SourceType {
	case store.SourceImage:
		if in.Image == "" || strings.ContainsAny(in.Image, " \t\r\n\x00") {
			return web.Invalid("image", "a Docker image reference is required")
		}
		if in.RegistryID != "" {
			if err := st.InOrg(r, store.KindRegistry, in.RegistryID); errors.Is(err, store.ErrNotFound) {
				return web.Invalid("registry_id", "registry not found")
			} else if err != nil {
				return web.Fail(err)
			}
			registry, err := st.GetRegistry(r, in.RegistryID)
			if err != nil {
				return web.Fail(err)
			}
			if registry.Server != store.ImageServer(in.Image) {
				return web.Invalid("registry_id", "choose credentials for the registry that hosts this image")
			}
		}
	case store.SourceGit:
		repo, err := url.Parse(in.Git.Repository)
		if !gitsource.SSHRepo(in.Git.Repository) && (err != nil || repo.Scheme != "https" || repo.Host == "" || repo.User != nil) {
			return web.Invalid("git_repo", "enter a Git repository HTTPS URL or an SSH URL with a deploy key")
		}
		if in.Git.Branch == "" {
			in.Git.Branch = "main"
		}
		if in.Git.ConnectionID != "" {
			if err := st.InOrg(r, store.KindGitSource, in.Git.ConnectionID); errors.Is(err, store.ErrNotFound) {
				return web.Invalid("git_source_id", "Git connection not found")
			} else if err != nil {
				return web.Fail(err)
			}
			git := services.From(r).GitSources
			if git == nil {
				return web.Invalid("git_source_id", "Git connections are unavailable")
			}
			if err := git.CheckRepository(r, in.Git.ConnectionID, in.Git.Repository); err != nil {
				return web.Invalid("git_repo", err.Error())
			}
		} else if gitsource.SSHRepo(in.Git.Repository) {
			return web.Invalid("git_source_id", "an SSH repository needs a deploy key connection")
		}
		for field, value := range map[string]string{"build_context": in.Git.BuildContext, "dockerfile_path": in.Git.Dockerfile, "build_options.output_dir": in.Git.Options.OutputDir} {
			clean := path.Clean(value)
			if path.IsAbs(value) || clean == ".." || strings.HasPrefix(clean, "../") || strings.ContainsAny(value, "\\\x00\r\n") {
				return web.Invalid(field, "choose a path inside the repository")
			}
		}
		switch in.Git.Builder {
		case "", store.BuilderAuto, store.BuilderDockerfile, store.BuilderRailpack, store.BuilderNixpacks, store.BuilderBuildpacks, store.BuilderStatic:
		default:
			return web.Invalid("builder", "choose a supported builder")
		}
	default:
		return web.Invalid("source_type", "choose an image or a Git repository")
	}
	return nil
}

func PushDeploy(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	params, err := r.Bind[struct {
		On bool `json:"on"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	st := services.Store(r)
	available, err := pushDeployAvailable(r, st, app)
	if err != nil {
		return web.Fail(err)
	}
	if !available {
		return web.Abort(http.StatusUnprocessableEntity)
	}
	if err := st.SetAppPushDeploy(r, app.ID, params.On); err != nil {
		return web.Fail(err)
	}
	return settingsRedirect(r, app)
}

func pushDeployAvailable(r *web.Request, st *store.Store, app store.App) (bool, error) {
	if app.SourceType == store.SourceGit {
		if app.Git.ConnectionID == "" {
			return false, nil
		}
		if err := st.InOrg(r, store.KindGitSource, app.Git.ConnectionID); errors.Is(err, store.ErrNotFound) {
			return false, nil
		} else if err != nil {
			return false, err
		}
		connection, err := st.GetGitConnection(r, app.Git.ConnectionID)
		return err == nil && connection.Type == "github_app", err
	}
	registry, err := st.GetRegistrySettings(r)
	return err == nil && registry.Enabled && registry.Domain != "" && strings.HasPrefix(app.Image, registry.Domain+"/"), err
}

func validWatchPaths(paths []string) bool {
	if len(paths) > 50 {
		return false
	}
	for _, pattern := range paths {
		pattern = strings.TrimPrefix(pattern, "!")
		if pattern == "" || len(pattern) > 200 || strings.ContainsAny(pattern, "\x00\r\n\\") {
			return false
		}
		for _, part := range strings.Split(strings.TrimSuffix(pattern, "/"), "/") {
			if part == "" || part == "." || part == ".." {
				return false
			}
		}
	}
	return true
}
