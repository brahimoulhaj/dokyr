package apps

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"time"

	"go.laravel.com/web"

	"app/internal/store"
	"app/models"
	"app/services"
	"app/teams"
)

func authorizeAppChanges(r *web.Request, old, next store.AppInput) *web.Response {
	team := teams.FromContext(r)
	if team == nil {
		return web.Abort(http.StatusForbidden)
	}
	if team.Role == models.Owner || team.Role == models.Admin {
		return nil
	}

	for _, mount := range next.Mounts {
		if slices.Contains(old.Mounts, mount) {
			continue
		}
		if mount.Type == "bind" || (mount.Type == "volume" && store.ReservedVolumeName(mount.Source)) {
			return web.Abortf(http.StatusForbidden, "Only administrators can mount host paths or panel volumes.")
		}
	}
	if next.SourceType == store.SourceGit && next.Git.Builder == store.BuilderBuildpacks && next.Git.Options.Image != "" &&
		(old.Git.Builder != store.BuilderBuildpacks || old.Git.Options.Image != next.Git.Options.Image) {
		return web.Abortf(http.StatusForbidden, "Only administrators can choose a Buildpacks builder image.")
	}
	executionChanged := old.SourceType != next.SourceType || old.Image != next.Image || old.RegistryID != next.RegistryID ||
		old.StartCommand != next.StartCommand || old.Git != next.Git || !slices.Equal(old.Processes, next.Processes)
	if executionChanged {
		holdsHostData := slices.ContainsFunc(old.Mounts, func(m store.AppMount) bool {
			return m.Type == "bind" || (m.Type == "volume" && store.ReservedVolumeName(m.Source))
		})
		if !holdsHostData && r.PathValue("app") != "" {
			if runtime := services.From(r).Deployer; runtime != nil {
				// The saved settings can differ from the running container until the next deployment.
				paths, err := runtime.HostPaths(r, r.PathValue("app"))
				holdsHostData = err == nil && len(paths) > 0
			}
		}
		if holdsHostData {
			return web.Abortf(http.StatusForbidden, "Only administrators can change what runs in an app that mounts a host path or panel volume.")
		}
	}
	if next.SourceType == store.SourceGit && next.Git.Repository != old.Git.Repository {
		if repo, err := url.Parse(next.Git.Repository); err == nil && repo.Scheme == "https" {
			ctx, cancel := context.WithTimeout(r, 3*time.Second)
			defer cancel()
			addresses, _ := net.DefaultResolver.LookupNetIP(ctx, "ip", repo.Hostname())
			for _, addr := range addresses {
				ip := addr.Unmap()
				if !ip.IsGlobalUnicast() || ip.IsPrivate() || netip.MustParsePrefix("100.64.0.0/10").Contains(ip) {
					return web.Abortf(http.StatusForbidden, "Only administrators can use a Git repository on the server's private network.")
				}
			}
		}
	}
	return nil
}
