package api

import (
	"context"
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"net/url"
	"time"

	"panel/internal/gitsource"
	"panel/internal/store"
)

// panelOrigin is the address a Git host reaches the panel at: its domain, else the address
// it was installed with. "" when there is none but this machine's own.
func (s *Server) panelOrigin(ctx context.Context) (string, error) {
	domain, _, err := s.store.GetSetting(ctx, store.SettingPanelDomain)
	if err != nil {
		return "", err
	}
	if domain != "" {
		return "https://" + domain, nil
	}
	u, err := url.Parse(s.authPublicURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.Hostname() == "localhost" {
		return "", nil
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil && (ip.IsLoopback() || ip.IsUnspecified()) {
		return "", nil
	}
	return u.Scheme + "://" + u.Host, nil
}

// webhookTables are the tables whose changes can call for another set of webhooks: the apps
// and their repositories, the connections, the panel's domain.
var webhookTables = map[string]bool{"apps": true, "git_sources": true, "settings": true}

// KeepWebhooks keeps the push webhooks of GitLab connections in step with the apps until ctx
// ends: soon after a change, and every interval for what failed.
func (s *Server) KeepWebhooks(ctx context.Context, interval time.Duration) {
	sub, stop := s.store.Changes().Subscribe()
	defer stop()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if err := s.syncWebhooks(ctx); err != nil && ctx.Err() == nil {
			s.log.Error("sync webhooks", "error", err)
		}
		for changed := false; !changed; {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				changed = true
			case <-sub.Ready:
				for _, table := range sub.Drain() {
					changed = changed || webhookTables[table]
				}
				if changed { // several apps are often made at once
					select {
					case <-ctx.Done():
						return
					case <-time.After(time.Second):
					}
				}
			}
		}
	}
}

func (s *Server) syncWebhooks(ctx context.Context) error {
	if s.git == nil {
		return nil
	}
	origin, err := s.panelOrigin(ctx)
	if err != nil {
		return err
	}
	return s.git.SyncWebhooks(ctx, origin)
}

// handleUpdateGitLab changes a GitLab connection's token, and whether the panel makes
// webhooks with it.
func (s *Server) handleUpdateGitLab(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token    string `json:"token"` // empty: the saved one stays
		Webhooks bool   `json:"webhooks"`
	}
	if !readJSON(w, r, &in) || !s.webhooksPossible(w, r, in.Webhooks) {
		return
	}
	c, err := s.git.UpdateGitLab(r.Context(), r.PathValue("id"), in.Token, in.Webhooks)
	if s.gitError(w, "update gitlab connection", err) {
		return
	}
	detail := "webhooks off"
	if in.Webhooks {
		detail = "webhooks on"
	}
	if in.Token != "" {
		detail += ", new token"
	}
	s.audit(r, "git_source.update", "git_source", c.ID, c.Name, detail)
	writeJSON(w, http.StatusOK, toGitSourceJSON(c))
}

// webhooksPossible refuses to turn webhooks on for a panel a Git host cannot reach.
func (s *Server) webhooksPossible(w http.ResponseWriter, r *http.Request, on bool) bool {
	if !on {
		return true
	}
	origin, err := s.panelOrigin(r.Context())
	if err != nil {
		s.internal(w, "panel address", err)
		return false
	}
	return origin != "" || !s.gitError(w, "webhooks", gitsource.ErrNoAddress)
}

// handleGitLabHook is POST /api/hooks/gitlab/<id>: a webhook the panel made in a GitLab
// project. GitLab sends its secret along; nothing is read before it is checked. A push
// deploys the apps of that connection on that repository and branch, like a GitHub App's.
func (s *Server) handleGitLabHook(w http.ResponseWriter, r *http.Request) {
	if !s.requireDeployer(w) {
		return
	}
	if s.git == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "Git connections are not available on this panel")
		return
	}
	hook, err := s.git.GitLabWebhook(r.Context(), r.PathValue("id"))
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		s.internal(w, "gitlab hook", err)
		return
	}
	// The same answer for an unknown webhook and a wrong secret.
	if err != nil || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Gitlab-Token")), []byte(hook.Secret)) != 1 {
		writeError(w, http.StatusUnauthorized, "unauthorized", "not a delivery of a webhook of this panel")
		return
	}
	ev, err := readHookEvent(r)
	if err != nil {
		invalid(w, err.Error())
		return
	}
	if err := s.store.NoteGitWebhookDelivery(r.Context(), r.PathValue("id")); err != nil && !errors.Is(err, store.ErrNotFound) {
		s.log.Error("note webhook delivery", "error", err)
	}
	// The repository is the one the webhook was made in, whatever the body says.
	s.deployPush(w, r, ev, hook.ConnectionID, "push (GitLab)", func(a store.App) bool { return hook.Covers(a.Git.Repository) })
}
