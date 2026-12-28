package gitsource

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"panel/internal/brand"
	"panel/internal/store"
)

// A GitLab connection whose token may manage webhooks gets one push webhook in every
// repository its apps deploy from, so that a push deploys at once. SyncWebhooks makes the
// webhooks match the apps: it is safe to run at any time, and does nothing when they do.

// GitLabWebhookPath is followed by the id of a webhook: where GitLab reports its pushes.
const GitLabWebhookPath = "/api/hooks/gitlab/"

const (
	webhookRetry   = 15 * time.Minute // after a failure
	webhookRefresh = 24 * time.Hour   // a working one is written again: someone may have removed or changed it
)

// WebhookRepo is the state of the webhook of one repository.
type WebhookRepo struct {
	Repository     string
	Installed      bool      // it is on GitLab
	LastDeliveryAt time.Time // zero: GitLab reported no push yet
	Error          string
	baseURL        string
}

// Covers tells whether an app's repository URL is this repository.
func (r WebhookRepo) Covers(repository string) bool {
	name, err := repoOnHost(r.baseURL, repository)
	return err == nil && strings.EqualFold(name, r.Repository)
}

// Webhook is what checking a delivery needs.
type Webhook struct {
	WebhookRepo
	ConnectionID string
	Secret       string
}

// GitLabWebhook finds a webhook by the id in its URL; store.ErrNotFound when there is none,
// or its connection's webhooks are turned off.
func (s *Service) GitLabWebhook(ctx context.Context, webhookID string) (Webhook, error) {
	h, err := s.st.GetGitWebhook(ctx, webhookID)
	if err != nil {
		return Webhook{}, err
	}
	row, err := s.st.GetGitConnection(ctx, h.ConnectionID)
	if err != nil {
		return Webhook{}, err
	}
	c, err := s.open(row)
	if err != nil {
		return Webhook{}, err
	}
	if !c.Webhooks { // turned off, and GitLab did not let go of it yet
		return Webhook{}, store.ErrNotFound
	}
	secret, err := s.box.Decrypt(h.Secret)
	if err != nil {
		return Webhook{}, err
	}
	return Webhook{WebhookRepo: webhookRepo(row, h), ConnectionID: row.ID, Secret: string(secret)}, nil
}

func webhookRepo(row store.GitConnection, h store.GitWebhook) WebhookRepo {
	return WebhookRepo{Repository: h.Repository, Installed: h.HookID != 0, LastDeliveryAt: h.LastDeliveryAt, Error: h.Error, baseURL: row.BaseURL}
}

// withWebhooks adds the state of its webhooks to a connection.
func (s *Service) withWebhooks(ctx context.Context, row store.GitConnection, out Connection) (Connection, error) {
	if row.Type != store.GitTypeGitLab {
		return out, nil
	}
	hooks, err := s.st.GitWebhooks(ctx, row.ID)
	if err != nil {
		return out, err
	}
	for _, h := range hooks {
		out.WebhookRepos = append(out.WebhookRepos, webhookRepo(row, h))
	}
	return out, nil
}

// SyncWebhooks makes, changes and removes webhooks so that every repository an app deploys
// from on push, through a GitLab connection that asks for it, has one that reports to the
// panel at origin. origin is empty when GitLab cannot reach the panel. A webhook that fails
// keeps its reason; the error returned is for what is not GitLab's doing.
func (s *Service) SyncWebhooks(ctx context.Context, origin string) error {
	s.hooks.Lock()
	defer s.hooks.Unlock()
	rows, err := s.st.ListGitConnections(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, row := range rows {
		if row.Type != store.GitTypeGitLab {
			continue
		}
		c, err := s.open(row)
		if err == nil {
			err = s.syncConnection(ctx, row, c, origin)
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (s *Service) syncConnection(ctx context.Context, row store.GitConnection, c creds, origin string) error {
	want := map[string]string{} // lower case → as the app has it
	if c.Webhooks {
		apps, err := s.st.AppsByGitConnection(ctx, row.ID)
		if err != nil {
			return err
		}
		for _, a := range apps {
			if name, err := repoOnHost(row.BaseURL, a.Git.Repository); err == nil && a.PushDeploy {
				want[strings.ToLower(name)] = name
			}
		}
	}
	hooks, err := s.st.GitWebhooks(ctx, row.ID)
	if err != nil {
		return err
	}
	for _, h := range hooks {
		key := strings.ToLower(h.Repository)
		if _, ok := want[key]; !ok {
			if err := s.removeWebhook(ctx, row, c, h); err != nil {
				return err
			}
			continue
		}
		delete(want, key)
		if err := s.keepWebhook(ctx, row, c, h, origin); err != nil {
			return ignoreLimit(err)
		}
	}
	missing := make([]string, 0, len(want))
	for _, name := range want {
		missing = append(missing, name)
	}
	slices.Sort(missing)
	for _, name := range missing {
		sealed, err := s.box.Encrypt([]byte(randomHex(24)))
		if err != nil {
			return err
		}
		h, err := s.st.CreateGitWebhook(ctx, row.ID, name, sealed)
		if err != nil {
			return err
		}
		if err := s.keepWebhook(ctx, row, c, h, origin); err != nil {
			return ignoreLimit(err)
		}
	}
	return nil
}

// errRateLimit ends a round: GitLab takes a few new webhooks a minute, the next round goes on.
var errRateLimit = errors.New("GitLab asks to slow down")

func ignoreLimit(err error) error {
	if errors.Is(err, errRateLimit) {
		return nil
	}
	return err
}

// keepWebhook makes sure the webhook h is on GitLab and reports to origin.
func (s *Service) keepWebhook(ctx context.Context, row store.GitConnection, c creds, h store.GitWebhook, origin string) error {
	target := ""
	if origin != "" {
		target = origin + GitLabWebhookPath + h.ID
	}
	age := time.Since(h.UpdatedAt)
	switch {
	case h.URL != target:
	case h.Error != "" && age < webhookRetry:
		return nil
	case h.Error == "" && h.HookID != 0 && age < webhookRefresh:
		return nil
	}
	h.URL, h.Error = target, ""
	err := ErrNoAddress
	if target != "" {
		var secret []byte
		if secret, err = s.box.Decrypt(h.Secret); err != nil {
			return err
		}
		h.HookID, err = s.putGitLabHook(ctx, row.BaseURL, c.Token, h.Repository, h.HookID, target, string(secret))
	}
	if err != nil {
		var ae *apiError
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.As(err, &ae) && ae.Status == 429 {
			return errRateLimit
		}
		h.Error = webhookProblem(err)
	}
	return s.st.SaveGitWebhook(ctx, h)
}

// removeWebhook takes a webhook off GitLab and forgets it. One the token can no longer
// reach is only forgotten: the panel refuses what it still reports.
func (s *Service) removeWebhook(ctx context.Context, row store.GitConnection, c creds, h store.GitWebhook) error {
	if h.HookID != 0 {
		if h.Error != "" && time.Since(h.UpdatedAt) < webhookRetry {
			return nil
		}
		_, err := s.call(ctx, "DELETE", gitlabHooks(row.BaseURL, h.Repository)+"/"+strconv.FormatInt(h.HookID, 10), gitlabAuth(c.Token), nil)
		var ae *apiError
		if err != nil && (!errors.As(err, &ae) || ae.Status == 429 || ae.Status >= 500) {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			h.Error = webhookProblem(err)
			return s.st.SaveGitWebhook(ctx, h)
		}
	}
	return s.st.DeleteGitWebhook(ctx, h.ID)
}

// removeWebhooks takes every webhook of a connection off GitLab, as far as it can.
func (s *Service) removeWebhooks(ctx context.Context, row store.GitConnection, c creds) error {
	hooks, err := s.st.GitWebhooks(ctx, row.ID)
	if err != nil {
		return err
	}
	for _, h := range hooks {
		h.Error = "" // now, even when it failed a moment ago
		if err := s.removeWebhook(ctx, row, c, h); err != nil {
			return err
		}
	}
	return nil
}

func gitlabHooks(baseURL, fullName string) string {
	return baseURL + "/api/v4/projects/" + url.PathEscape(fullName) + "/hooks"
}

// putGitLabHook writes the webhook hookID of a project, or makes one when there is none (any
// more), and returns its id. The address names the webhook, so one GitLab made without the
// panel hearing of it is found again.
func (s *Service) putGitLabHook(ctx context.Context, baseURL, token, fullName string, hookID int64, target, secret string) (int64, error) {
	hooks := gitlabHooks(baseURL, fullName)
	// GitLab forgets the secret when the address changes, so both are always sent.
	body := map[string]any{
		"url": target, "token": secret, "name": brand.Name, "description": "Deploys on push. Managed by " + brand.Name + ".",
		"push_events": true, "tag_push_events": false, "enable_ssl_verification": true,
	}
	var out struct {
		ID int64 `json:"id"`
	}
	if hookID == 0 {
		var list []struct {
			ID  int64  `json:"id"`
			URL string `json:"url"`
		}
		if _, err := s.call(ctx, "GET", hooks+"?per_page=100", gitlabAuth(token), &list); err != nil {
			return 0, err
		}
		for _, h := range list {
			if h.URL == target {
				hookID = h.ID
			}
		}
	}
	if hookID != 0 {
		_, err := s.send(ctx, "PUT", hooks+"/"+strconv.FormatInt(hookID, 10), gitlabAuth(token), body, nil)
		var ae *apiError
		if err == nil || !errors.As(err, &ae) || ae.Status != 404 {
			return hookID, err
		}
	}
	if _, err := s.send(ctx, "POST", hooks, gitlabAuth(token), body, &out); err != nil {
		return 0, err
	}
	if out.ID == 0 {
		return 0, errors.New("GitLab answered without the webhook's id")
	}
	return out.ID, nil
}

// ErrNoAddress means GitLab has nowhere to report pushes to.
var ErrNoAddress = invalidf("GitLab needs a public address of this panel to report pushes to: set the panel's domain in Settings first")

func webhookProblem(err error) string {
	var ae *apiError
	if errors.As(err, &ae) {
		switch ae.Status {
		case 401, 403:
			err = invalidf("the token may not manage webhooks here: it needs the api scope, and the Maintainer role on the project")
		case 404:
			err = invalidf("GitLab has no such project, or the token cannot see it")
		}
	}
	return strings.TrimPrefix(err.Error(), ErrInvalid.Error()+": ")
}

// checkWebhookScope refuses (as ErrInvalid) a token that says it cannot manage webhooks. A
// GitLab that does not tell is believed: the webhook then carries the error.
func (s *Service) checkWebhookScope(ctx context.Context, baseURL, token string) error {
	var self struct {
		Scopes []string `json:"scopes"`
	}
	if _, err := s.call(ctx, "GET", baseURL+"/api/v4/personal_access_tokens/self", gitlabAuth(token), &self); err != nil {
		return nil
	}
	if len(self.Scopes) > 0 && !slices.Contains(self.Scopes, "api") && !slices.Contains(self.Scopes, "granular") {
		return invalidf("this token cannot create webhooks: it needs the api scope")
	}
	return nil
}

// UpdateGitLab changes the access token of a GitLab connection (empty keeps it), and whether
// the panel makes webhooks with it. Turned off, the webhooks are removed at once.
func (s *Service) UpdateGitLab(ctx context.Context, connID, token string, webhooks bool) (Connection, error) {
	s.hooks.Lock()
	defer s.hooks.Unlock()
	row, c, err := s.load(ctx, connID)
	if err != nil {
		return Connection{}, err
	}
	if row.Type != store.GitTypeGitLab {
		return Connection{}, invalidf("only a GitLab connection has an access token to change")
	}
	next := c
	next.Webhooks = webhooks
	if strings.TrimSpace(token) != "" {
		if next.Token, err = s.checkGitLabToken(ctx, row.BaseURL, token); err != nil {
			return Connection{}, err
		}
	}
	if webhooks {
		if err := s.checkWebhookScope(ctx, row.BaseURL, next.Token); err != nil {
			return Connection{}, err
		}
	} else if err := s.removeWebhooks(ctx, row, c); err != nil { // with the token that made them
		return Connection{}, err
	}
	sealed, err := s.seal(next)
	if err != nil {
		return Connection{}, err
	}
	if err := s.st.SetGitConnectionSecret(ctx, row.ID, sealed); err != nil {
		return Connection{}, err
	}
	if err := s.st.ClearGitWebhookErrors(ctx, row.ID); err != nil {
		return Connection{}, err
	}
	return s.withWebhooks(ctx, row, s.public(row, next))
}
