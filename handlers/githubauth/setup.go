package githubauth

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"

	"go.laravel.com/date"
	"go.laravel.com/web"

	"app/internal/auth"
	"app/internal/brand"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/support/authflow"
	"app/teams"
)

const SetupCallbackPath = "/api/auth/github/setup/callback"

var githubSetupCode = regexp.MustCompile(`^[A-Za-z0-9_-]{1,200}$`)

func canSetup(r *web.Request) bool {
	team := teams.FromContext(r)
	return team != nil && !team.Suspended && (team.Role == models.Admin || team.Role == models.Owner) && (!services.From(r).MultiTenant || models.CurrentUser(r).PlatformAdmin)
}

func startSetup(r *web.Request, origin, userID string) *web.Response {
	f := loginFlow{Origin: origin, UserID: userID, State: auth.NewToken(), Expires: date.Now(r).Add(flowTTL)}
	manifest, err := json.Marshal(map[string]any{
		"name":                brand.Slug + "-signin-" + auth.NewToken()[:8],
		"url":                 f.Origin,
		"description":         "Sign in to your " + brand.Name + " panel with GitHub.",
		"redirect_url":        f.Origin + SetupCallbackPath,
		"callback_urls":       []string{f.Origin + CallbackPath},
		"hook_attributes":     map[string]any{"url": f.Origin, "active": false},
		"public":              false,
		"default_permissions": map[string]string{},
		"default_events":      []string{},
	})
	if err != nil {
		return web.Fail(err)
	}
	r.Session().Put("github.setup", f)
	return web.JSON(map[string]string{"action_url": "https://github.com/settings/apps/new?state=" + url.QueryEscape(f.State), "manifest": string(manifest)}).WithHeader("Cache-Control", "no-store")
}

func SetupCallback(r *web.Request) *web.Response {
	fail := web.Redirect("/settings?tab=security&auth_error=github")
	f, ok := r.Session().Pull[loginFlow]("github.setup")
	q, err := r.Query[CallbackQuery]()
	if !ok || err != nil || !canSetup(r) || f.UserID != models.CurrentUser(r).ID || f.State == "" || q.State != f.State || q.Error != "" || !githubSetupCode.MatchString(q.Code) || !date.Now(r).Before(f.Expires) {
		return fail
	}
	origin, err := authflow.Origin(r)
	if err != nil || origin != f.Origin {
		return fail
	}
	cfg, err := exchangeGitHubManifest(r, q.Code)
	if err != nil || services.Store(r).CreateGitHubLoginConfig(r, cfg) != nil {
		return fail
	}
	return web.Redirect(authorizeURL(r, origin, f.UserID, cfg)).WithHeader("Cache-Control", "no-store")
}

func exchangeGitHubManifest(ctx context.Context, code string) (store.GitHubLoginConfig, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.github.com/app-manifests/"+code+"/conversions", nil)
	if err != nil {
		return store.GitHubLoginConfig{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	res, err := HTTPClient.Do(req)
	if err != nil {
		return store.GitHubLoginConfig{}, err
	}
	defer res.Body.Close()
	var app struct {
		ID           int64  `json:"id"`
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
	}
	err = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&app)
	if err != nil || res.StatusCode != http.StatusCreated || app.ID <= 0 || app.ClientID == "" || app.ClientSecret == "" || len(app.ClientID) > 200 || len(app.ClientSecret) > 500 {
		return store.GitHubLoginConfig{}, errors.New("GitHub returned an invalid sign-in app")
	}
	return store.GitHubLoginConfig{ClientID: app.ClientID, ClientSecret: app.ClientSecret}, nil
}
