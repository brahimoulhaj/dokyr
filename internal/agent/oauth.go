package agent

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"panel/internal/store"
)

// OAuthCallbackPort is the fixed internal port inside every agent container that
// Dokyr's public OAuth callback endpoint forwards to.
const OAuthCallbackPort = 14550

func generateOAuthToken() (string, error) {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "dkr_oa_" + base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// EnsureOAuthToken guarantees an agent has a fixed, unguessable OAuth callback token
// (backfilling agents created before oauth_token was added).
func (s *Service) EnsureOAuthToken(ctx context.Context, a store.AgentInstance) string {
	if a.OAuthToken != "" {
		return a.OAuthToken
	}
	tok, err := generateOAuthToken()
	if err != nil {
		return ""
	}
	if err := s.st.SetAgentOAuthToken(ctx, a.ID, tok); err != nil {
		return ""
	}
	return tok
}

// OAuthCallbackURL returns the fixed public HTTPS callback URL for this agent,
// or "" if the panel has no public URL configured yet.
func (s *Service) OAuthCallbackURL(ctx context.Context, a store.AgentInstance) string {
	tok := s.EnsureOAuthToken(ctx, a)
	if tok == "" || s.PublicURL == nil {
		return ""
	}
	base := strings.TrimRight(strings.TrimSpace(s.PublicURL(ctx)), "/")
	if base == "" {
		return ""
	}
	return base + "/api/agent-oauth/" + tok + "/callback"
}

// ServeOAuthCallback handles GET /api/agent-oauth/{token}/callback from any remote browser
// (phone, Telegram, Teams, laptop) without requiring a Dokyr session cookie. It validates
// the per-agent token and forwards strictly to http://<agent-container>:14550/callback.
func (s *Service) ServeOAuthCallback(w http.ResponseWriter, r *http.Request, token string) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	q := r.URL.Query()
	if q.Get("code") == "" && q.Get("error") == "" {
		http.Error(w, "missing OAuth code or error parameter", http.StatusBadRequest)
		return
	}
	a, err := s.st.GetAgentByOAuthToken(r.Context(), strings.TrimSpace(token))
	if err != nil {
		http.NotFound(w, r)
		return
	}

	target := fmt.Sprintf("http://%s:%d/callback", ContainerName(a.ID), OAuthCallbackPort)
	if s.OAuthTargetOverride != nil {
		if ov := s.OAuthTargetOverride(a.ID); ov != "" {
			target = strings.TrimRight(ov, "/") + "/callback"
		}
	}
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}

	upReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target, nil)
	if err != nil {
		http.Error(w, "invalid callback target", http.StatusBadGateway)
		return
	}
	client := s.HTTPClient
	if client == nil {
		client = &http.Client{
			Timeout: 10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	resp, err := client.Do(upReq)
	if err != nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, `<!doctype html><html><body style="font-family:system-ui;max-width:480px;margin:4rem auto;padding:1rem">`+
			`<h3>Agent OAuth listener is not waiting</h3>`+
			`<p>No OAuth login is currently listening on port `+strconv.Itoa(OAuthCallbackPort)+` inside this agent. Start the OAuth login in your agent first, then open the authorization link again.</p>`+
			`</body></html>`)
		return
	}
	defer resp.Body.Close()

	if ct := resp.Header.Get("Content-Type"); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, io.LimitReader(resp.Body, 512*1024))
}
