package mcpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"app/internal/auth"
	"app/internal/brand"
	"app/internal/store"
)

const githubLoginCallback = "/api/auth/github/callback"

const loginFlowTTL = 5 * time.Minute

type loginFlow struct {
	Kind, Origin, UserID, SessionHash, Name, Verifier, ClientID string
	Session                                                     webauthn.SessionData
	Expires                                                     time.Time
}

// Ephemeral, single-use challenges are browser-bound and disappear on restart.
type loginFlows struct {
	mu        sync.Mutex
	passkeyMu sync.Mutex // serialize counter validation and persistence
	pending   map[string]loginFlow
}

func flowCookieName(kind string) string { return brand.Slug + "_" + strings.ReplaceAll(kind, "-", "_") }

func sessionHash(r *http.Request) string {
	id, _ := r.Context().Value(browserSessionKey{}).(string)
	return auth.HashToken(id)
}

func (s *Server) beginLoginFlow(w http.ResponseWriter, f loginFlow) (string, error) {
	token := auth.NewToken()
	f.Expires = time.Now().Add(loginFlowTTL)
	s.loginFlows.mu.Lock()
	defer s.loginFlows.mu.Unlock()
	if s.loginFlows.pending == nil {
		s.loginFlows.pending = map[string]loginFlow{}
	}
	for k, v := range s.loginFlows.pending {
		if time.Now().After(v.Expires) {
			delete(s.loginFlows.pending, k)
		}
	}
	if len(s.loginFlows.pending) >= 1024 {
		return "", errors.New("too many pending sign-in requests")
	}
	s.loginFlows.pending[auth.HashToken(token)] = f
	http.SetCookie(w, &http.Cookie{Name: flowCookieName(f.Kind), Value: token, Path: "/settings/data/auth/", HttpOnly: true, Secure: strings.HasPrefix(f.Origin, "https://"), SameSite: http.SameSiteLaxMode, MaxAge: int(loginFlowTTL.Seconds())})
	return token, nil
}

func (s *Server) takeLoginFlow(w http.ResponseWriter, r *http.Request, kind string) (loginFlow, error) {
	c, err := r.Cookie(flowCookieName(kind))
	if err != nil {
		return loginFlow{}, errors.New("sign-in request expired; try again")
	}
	s.loginFlows.mu.Lock()
	f, ok := s.loginFlows.pending[auth.HashToken(c.Value)]
	delete(s.loginFlows.pending, auth.HashToken(c.Value))
	s.loginFlows.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: flowCookieName(kind), Path: "/settings/data/auth/", MaxAge: -1, HttpOnly: true, Secure: strings.HasPrefix(f.Origin, "https://"), SameSite: http.SameSiteLaxMode})
	origin, originErr := s.loginOrigin(r)
	if !ok || f.Kind != kind || time.Now().After(f.Expires) || originErr != nil || f.Origin != origin {
		return loginFlow{}, errors.New("sign-in request expired; try again")
	}
	if f.UserID != "" && (f.UserID != userFrom(r.Context()).ID || f.SessionHash == "" || f.SessionHash != sessionHash(r)) {
		return loginFlow{}, errors.New("sign-in session changed; try again")
	}
	return f, nil
}

func (s *Server) confirmLoginPassword(w http.ResponseWriter, r *http.Request, password string) bool {
	u := userFrom(r.Context())
	_, err := s.accounts.Login(r.Context(), u.Email, password)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "the current password is incorrect")
		return false
	}
	return true
}

func (s *Server) handleSecuritySettings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	u := userFrom(r.Context())
	keys, err := s.store.Passkeys(r.Context(), u.ID, "")
	if err != nil {
		s.internal(w, "passkeys", err)
		return
	}
	identity, err := s.store.GitHubIdentity(r.Context(), u.ID)
	if err != nil {
		s.internal(w, "github identity", err)
		return
	}
	cfg, err := s.store.GitHubLoginConfig(r.Context())
	if err != nil {
		s.internal(w, "github login config", err)
		return
	}
	origin, originErr := s.loginOrigin(r)
	callback := ""
	hint := ""
	if originErr == nil {
		callback = origin + githubLoginCallback
	} else {
		hint = originErr.Error()
	}
	writeJSON(w, http.StatusOK, map[string]any{"passkeys": keys, "github_identity": identity, "github_client_id": cfg.ClientID, "github_configured": cfg.ClientSecret != "" && cfg.ClientID != "", "callback_url": callback, "origin_error": hint})
}

func (s *Server) handleSaveGitHubLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
		Password     string `json:"password"`
	}
	if !readJSON(w, r, &in) || !s.confirmLoginPassword(w, r, in.Password) {
		return
	}
	in.ClientID = strings.TrimSpace(in.ClientID)
	in.ClientSecret = strings.TrimSpace(in.ClientSecret)
	if len(in.ClientID) > 200 || len(in.ClientSecret) > 500 {
		writeError(w, 422, "invalid", "invalid GitHub application credentials")
		return
	}
	if in.ClientID != "" {
		old, err := s.store.GitHubLoginConfig(r.Context())
		if err != nil {
			s.internal(w, "github config", err)
			return
		}
		if in.ClientSecret == "" && in.ClientID == old.ClientID {
			in.ClientSecret = old.ClientSecret
		}
		if in.ClientSecret == "" {
			writeError(w, 422, "invalid", "GitHub client secret is required")
			return
		}
	}
	if err := s.store.SetGitHubLoginConfig(r.Context(), store.GitHubLoginConfig{ClientID: in.ClientID, ClientSecret: in.ClientSecret}); err != nil {
		s.internal(w, "save github login", err)
		return
	}
	// Invalidate ceremonies begun before a configuration change.
	s.loginFlows.mu.Lock()
	clear(s.loginFlows.pending)
	s.loginFlows.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

type passkeyUser struct {
	store.User
	Credentials []webauthn.Credential
}

func (s *Server) passkeyUser(ctx context.Context, u store.User, rpID string) (passkeyUser, error) {
	keys, err := s.store.Passkeys(ctx, u.ID, rpID)
	if err != nil {
		return passkeyUser{}, err
	}
	out := passkeyUser{User: u}
	for _, key := range keys {
		var cred webauthn.Credential
		if err := json.Unmarshal(key.Credential, &cred); err != nil {
			return out, err
		}
		out.Credentials = append(out.Credentials, cred)
	}
	return out, nil
}

func passkeyRP(origin string) (*webauthn.WebAuthn, error) {
	u, err := url.Parse(origin)
	if err != nil {
		return nil, err
	}
	return webauthn.New(&webauthn.Config{RPDisplayName: brand.Name, RPID: u.Hostname(), RPOrigins: []string{origin}, AuthenticatorSelection: protocol.AuthenticatorSelection{ResidentKey: protocol.ResidentKeyRequirementRequired, UserVerification: protocol.VerificationRequired}})
}

func (s *Server) handleBeginPasskeyRegistration(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string `json:"name"`
		Password string `json:"password"`
	}
	if !readJSON(w, r, &in) || !s.confirmLoginPassword(w, r, in.Password) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 64 {
		writeError(w, 422, "invalid", "give the passkey a name (up to 64 characters)")
		return
	}
	origin, err := s.loginOrigin(r)
	if err != nil {
		writeError(w, 422, "origin", err.Error())
		return
	}
	rp, err := passkeyRP(origin)
	if err != nil {
		s.internal(w, "passkey RP", err)
		return
	}
	u, err := s.passkeyUser(r.Context(), userFrom(r.Context()), rp.Config.RPID)
	if err != nil {
		s.internal(w, "passkey user", err)
		return
	}
	if len(u.Credentials) >= 20 {
		writeError(w, 422, "limit", "remove an existing passkey before adding another")
		return
	}
	exclusions := []protocol.CredentialDescriptor{}
	for _, c := range u.Credentials {
		exclusions = append(exclusions, c.Descriptor())
	}
	options, session, err := rp.BeginRegistration(u, webauthn.WithExclusions(exclusions))
	if err != nil {
		s.internal(w, "passkey registration", err)
		return
	}
	if _, err = s.beginLoginFlow(w, loginFlow{Kind: "passkey-register", Origin: origin, UserID: u.ID, SessionHash: sessionHash(r), Name: in.Name, Session: *session}); err != nil {
		writeError(w, 429, "busy", err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, options)
}

func (s *Server) handleFinishPasskeyRegistration(w http.ResponseWriter, r *http.Request) {
	f, err := s.takeLoginFlow(w, r, "passkey-register")
	if err != nil {
		writeError(w, 400, "challenge", err.Error())
		return
	}
	rp, err := passkeyRP(f.Origin)
	if err != nil {
		s.internal(w, "passkey RP", err)
		return
	}
	u, err := s.passkeyUser(r.Context(), userFrom(r.Context()), rp.Config.RPID)
	if err != nil {
		s.internal(w, "passkey user", err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	cred, err := rp.FinishRegistration(u, f.Session, r)
	if err != nil {
		writeError(w, 400, "passkey", "could not verify this passkey; try again")
		return
	}
	data, err := json.Marshal(cred)
	if err != nil {
		s.internal(w, "passkey credential", err)
		return
	}
	if err = s.store.AddPasskey(r.Context(), store.Passkey{UserID: u.ID, RPID: rp.Config.RPID, CredentialID: base64.RawURLEncoding.EncodeToString(cred.ID), Name: f.Name, Credential: data}); err != nil {
		writeError(w, 409, "passkey", "this passkey could not be saved; it may already be registered")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeletePasskey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
	}
	if !readJSON(w, r, &in) || !s.confirmLoginPassword(w, r, in.Password) {
		return
	}
	if err := s.store.DeletePasskey(r.Context(), userFrom(r.Context()).ID, r.PathValue("id")); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, 404, "not_found", "passkey not found")
		} else {
			s.internal(w, "delete passkey", err)
		}
		return
	}
	w.WriteHeader(204)
}

func (s *Server) handleUnlinkGitHub(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
	}
	if !readJSON(w, r, &in) || !s.confirmLoginPassword(w, r, in.Password) {
		return
	}
	if err := s.store.UnlinkGitHub(r.Context(), userFrom(r.Context()).ID); err != nil {
		s.internal(w, "unlink github", err)
		return
	}
	w.WriteHeader(204)
}

func (u passkeyUser) WebAuthnID() []byte { return []byte(u.ID) }

func (u passkeyUser) WebAuthnName() string { return u.Email }

func (u passkeyUser) WebAuthnDisplayName() string { return u.Email }

func (u passkeyUser) WebAuthnCredentials() []webauthn.Credential { return u.Credentials }
