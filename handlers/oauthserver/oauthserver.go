package oauthserver

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/web"

	"app/handlers/oauthauth"
	panelauth "app/internal/auth"
	"app/internal/id"
	"app/internal/store"
	"app/services"
)

const (
	accessTTL  = time.Hour
	refreshTTL = 30 * 24 * time.Hour
)

func issuer(r *web.Request) string {
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func withCORS(res *web.Response) *web.Response {
	return res.
		WithHeader("Access-Control-Allow-Origin", "*").
		WithHeader("Access-Control-Allow-Methods", "GET, POST, OPTIONS").
		WithHeader("Access-Control-Allow-Headers", "Content-Type, Authorization")
}

func ProtectedResourceMetadata(r *web.Request) *web.Response {
	base := issuer(r)
	return withCORS(web.JSON(map[string]any{
		"resource":              base + "/mcp",
		"authorization_servers": []string{base},
		"scopes_supported":      []string{"mcp:read", "mcp:write"},
	}))
}

func AuthorizationServerMetadata(r *web.Request) *web.Response {
	base := issuer(r)
	return withCORS(web.JSON(map[string]any{
		"issuer":                                base,
		"authorization_endpoint":                base + "/oauth/authorize",
		"token_endpoint":                        base + "/oauth/token",
		"registration_endpoint":                 base + "/oauth/register",
		"revocation_endpoint":                   base + "/oauth/revoke",
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":      []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"none"},
		"scopes_supported":                      []string{"mcp:read", "mcp:write"},
	}))
}

type registerInput struct {
	ClientName   string   `json:"client_name"`
	RedirectURIs []string `json:"redirect_uris"`
}

func Register(r *web.Request) *web.Response {
	in, err := r.Bind[registerInput]()
	if err != nil {
		return withCORS(web.JSON(map[string]string{"error": "invalid_client_metadata"}).WithStatus(http.StatusBadRequest))
	}
	if len(in.RedirectURIs) == 0 {
		return withCORS(web.JSON(map[string]string{"error": "invalid_redirect_uri"}).WithStatus(http.StatusBadRequest))
	}

	name := strings.TrimSpace(in.ClientName)
	if name == "" {
		name = "OAuth Client"
	}

	client, err := services.Store(r).SaveOAuthClient(r, store.OAuthClient{
		ID:           "client_" + id.New(),
		Name:         name,
		RedirectURIs: in.RedirectURIs,
	})
	if err != nil {
		return web.Fail(err)
	}

	return withCORS(web.JSON(map[string]any{
		"client_id":                  client.ID,
		"client_name":                client.Name,
		"redirect_uris":              client.RedirectURIs,
		"token_endpoint_auth_method": "none",
	}).WithStatus(http.StatusCreated))
}

func Token(r *web.Request) *web.Response {
	grantType := r.FormValue("grant_type")
	switch grantType {
	case "authorization_code":
		return exchangeCode(r)
	case "refresh_token":
		return rotateRefresh(r)
	default:
		return withCORS(web.JSON(map[string]string{"error": "unsupported_grant_type"}).WithStatus(http.StatusBadRequest))
	}
}

func exchangeCode(r *web.Request) *web.Response {
	now := date.Now(r)
	code, ok := oauthauth.TakeCode(now, strings.TrimSpace(r.FormValue("code")))
	if !ok {
		return withCORS(web.JSON(map[string]string{"error": "invalid_grant"}).WithStatus(http.StatusBadRequest))
	}

	clientID := strings.TrimSpace(r.FormValue("client_id"))
	redirectURI := strings.TrimSpace(r.FormValue("redirect_uri"))
	verifier := r.FormValue("code_verifier")
	if clientID != code.ClientID || redirectURI != code.RedirectURI {
		return withCORS(web.JSON(map[string]string{"error": "invalid_grant"}).WithStatus(http.StatusBadRequest))
	}

	sum := sha256.Sum256([]byte(verifier))
	derived := base64.RawURLEncoding.EncodeToString(sum[:])
	if subtle.ConstantTimeCompare([]byte(derived), []byte(code.Challenge)) != 1 {
		return withCORS(web.JSON(map[string]string{"error": "invalid_grant"}).WithStatus(http.StatusBadRequest))
	}

	access := panelauth.NewToken()
	refresh := panelauth.NewToken()
	scoped := store.WithOrg(r.Context(), code.OrgID)
	grant, err := services.Store(r).CreateOAuthGrant(scoped, code.ClientID, code.UserID, code.Scope, code.Resource, store.OAuthTokens{
		AccessHash:       panelauth.HashToken(access),
		AccessExpiresAt:  now.Add(accessTTL),
		RefreshHash:      panelauth.HashToken(refresh),
		RefreshExpiresAt: now.Add(refreshTTL),
	})
	if err != nil {
		return web.Fail(err)
	}

	return withCORS(web.JSON(map[string]any{
		"access_token":  access,
		"token_type":    "Bearer",
		"expires_in":    int(accessTTL.Seconds()),
		"refresh_token": refresh,
		"scope":         wireScope(grant.Scope),
	}).WithHeader("Cache-Control", "no-store"))
}

func rotateRefresh(r *web.Request) *web.Response {
	now := date.Now(r)
	clientID := strings.TrimSpace(r.FormValue("client_id"))
	rawRefresh := strings.TrimSpace(r.FormValue("refresh_token"))
	if clientID == "" || rawRefresh == "" {
		return withCORS(web.JSON(map[string]string{"error": "invalid_request"}).WithStatus(http.StatusBadRequest))
	}

	access := panelauth.NewToken()
	refresh := panelauth.NewToken()
	grant, err := services.Store(r).RotateOAuthGrant(r, clientID, panelauth.HashToken(rawRefresh), store.OAuthTokens{
		AccessHash:       panelauth.HashToken(access),
		AccessExpiresAt:  now.Add(accessTTL),
		RefreshHash:      panelauth.HashToken(refresh),
		RefreshExpiresAt: now.Add(refreshTTL),
	})
	if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrRefreshReused) {
		return withCORS(web.JSON(map[string]string{"error": "invalid_grant"}).WithStatus(http.StatusBadRequest))
	}
	if err != nil {
		return web.Fail(err)
	}

	return withCORS(web.JSON(map[string]any{
		"access_token":  access,
		"token_type":    "Bearer",
		"expires_in":    int(accessTTL.Seconds()),
		"refresh_token": refresh,
		"scope":         wireScope(grant.Scope),
	}).WithHeader("Cache-Control", "no-store"))
}

func Revoke(r *web.Request) *web.Response {
	clientID := strings.TrimSpace(r.FormValue("client_id"))
	token := strings.TrimSpace(r.FormValue("token"))
	if token != "" {
		_ = services.Store(r).RevokeOAuthToken(r, clientID, panelauth.HashToken(token))
	}
	return withCORS(web.NoContent())
}

func wireScope(scope string) string {
	if scope == store.OAuthScopeRead {
		return "mcp:read"
	}
	return "mcp:read mcp:write"
}
