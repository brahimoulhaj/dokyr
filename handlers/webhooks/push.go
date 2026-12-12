package webhooks

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/web"

	"app/internal/registry"
	"app/internal/store"
	"app/services"
)

func RegistryPush(r *web.Request) *web.Response {
	runtime := services.From(r)
	if runtime.Registry == nil || runtime.Deployer == nil {
		return web.Abort(http.StatusServiceUnavailable)
	}
	if !runtime.Registry.CheckEvents(r.Header.Get("Authorization")) {
		return web.Abort(http.StatusUnauthorized)
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, (1<<20)+1))
	if err != nil || len(raw) > 1<<20 {
		return web.Abort(http.StatusBadRequest)
	}
	pushes, err := registry.ParseEvents(raw)
	if err != nil {
		return web.Abort(http.StatusBadRequest)
	}
	st := services.Store(r)
	settings, err := st.GetRegistrySettings(r)
	if err != nil {
		return web.Fail(err)
	}
	if settings.Enabled && settings.Domain != "" {
		go func() {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(r), 30*time.Second)
			defer cancel()
			for _, push := range pushes {
				apps, err := st.AppsByImage(ctx, settings.Domain+"/"+push.Repository+":"+push.Tag)
				if err != nil {
					slog.WarnContext(ctx, "find apps for registry push", "error", err)
					continue
				}
				for _, app := range apps {
					if !app.PushDeploy {
						continue
					}
					org, err := st.OrgOf(ctx, store.KindApp, app.ID)
					if err == nil {
						_, _, err = runtime.Deployer.DeployOrQueue(store.WithOrg(ctx, org), app.ID, "registry")
					}
					if err != nil {
						slog.WarnContext(ctx, "deploy registry push", "app_id", app.ID, "error", err)
					}
				}
			}
		}()
	}
	return web.NoContent()
}

func GitHubPush(r *web.Request) *web.Response {
	runtime := services.From(r)
	if runtime.GitSources == nil || runtime.Deployer == nil {
		return web.Abort(http.StatusServiceUnavailable)
	}
	id, err := strconv.ParseInt(r.Header.Get("X-GitHub-Hook-Installation-Target-ID"), 10, 64)
	signature, signed := strings.CutPrefix(r.Header.Get("X-Hub-Signature-256"), "sha256=")
	if err != nil || id <= 0 || !signed {
		return hookError(http.StatusUnauthorized, "not a signed delivery of a GitHub App")
	}
	connectionID, secret, err := runtime.GitSources.GitHubWebhook(r, id)
	if errors.Is(err, store.ErrNotFound) {
		return hookError(http.StatusNotFound, "no Git connection is this GitHub App")
	}
	if err != nil {
		return web.Fail(err)
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxHookBody+1))
	if err != nil || len(raw) > maxHookBody {
		return hookError(http.StatusUnprocessableEntity, "the body could not be read")
	}
	want, err := hex.DecodeString(signature)
	digest := hmac.New(sha256.New, []byte(secret))
	digest.Write(raw)
	if err != nil || !hmac.Equal(want, digest.Sum(nil)) {
		return hookError(http.StatusUnauthorized, "the signature does not match this app's webhook secret")
	}

	hook, err := parseHookEvent(r.Request, raw)
	if err != nil {
		return hookError(http.StatusUnprocessableEntity, err.Error())
	}
	if hook.kind == "ping" {
		return web.JSON(map[string]string{"status": "ok"})
	}
	if hook.kind != "push" {
		return ignored(hook.kind + " events do not deploy; send push events")
	}
	if hook.branch == "" || hook.delete || hook.repo == "" {
		return ignored("not a push to a branch")
	}

	st := services.Store(r)
	apps, err := st.AppsByGitConnection(r, connectionID)
	if err != nil {
		return web.Fail(err)
	}
	deployed := []string{}
	for _, app := range apps {
		if !app.PushDeploy || repoName(app.Git.Repository) != strings.ToLower(hook.repo) ||
			app.Git.Branch != hook.branch || hook.filesKnown && !watchMatch(app.WatchPaths, hook.files) || seenPush(app.ID, hook.after) {
			continue
		}
		org, err := st.OrgOf(r, store.KindApp, app.ID)
		if err == nil {
			_, _, err = runtime.Deployer.DeployOrQueue(store.WithOrg(r, org), app.ID, "push")
		}
		if err != nil {
			slog.WarnContext(r, "deploy GitHub push", "app_id", app.ID, "error", err)
			continue
		}
		deployed = append(deployed, app.Name)
	}
	return web.JSON(map[string]any{"status": "ok", "deployed": deployed}).WithStatus(http.StatusAccepted)
}

func hookError(status int, message string) *web.Response {
	return web.JSON(map[string]string{"message": message}).WithStatus(status)
}
