package mcpendpoint

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	sdkauth "github.com/modelcontextprotocol/go-sdk/auth"
	"go.laravel.com/web"

	"app/internal/account"
	panelauth "app/internal/auth"
	"app/internal/brand"
	"app/internal/mcpserver"
	"app/internal/store"
	"app/services"
)

type principal struct {
	user     store.User
	orgID    string
	readOnly bool
}

type principalKey struct{}

const principalExtra = "principal"

// Handler returns an http.Handler mounting internal/mcpserver unchanged on /mcp.
// Planned to move onto the Laravel AI SDK once 1.0 ships.
func Handler() http.Handler {
	servers := mcpserver.New(brand.Version, &panelCaller{})
	transport := servers.Handler(func(r *http.Request) mcpserver.Access {
		p := principalOf(sdkauth.TokenInfoFromContext(r.Context()))
		if p == nil {
			return mcpserver.Access{ReadOnly: true}
		}
		admin := p.user.Role == account.RoleOwner || p.user.Role == account.RoleAdmin
		return mcpserver.Access{Admin: admin, ReadOnly: p.readOnly}
	})

	withInfo := sdkauth.RequireBearerToken(func(ctx context.Context, _ string, r *http.Request) (*sdkauth.TokenInfo, error) {
		p, _ := r.Context().Value(principalKey{}).(*principal)
		if p == nil {
			return nil, sdkauth.ErrInvalidToken
		}
		scopes := []string{"mcp:read"}
		if !p.readOnly {
			scopes = append(scopes, "mcp:write")
		}
		return &sdkauth.TokenInfo{
			UserID: p.user.ID,
			Scopes: scopes,
			Extra:  map[string]any{principalExtra: p},
		}, nil
	}, &sdkauth.RequireBearerTokenOptions{AllowMissingExpiration: true})(transport)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !originAllowed(r) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"cross_origin","message":"cross-origin request blocked"}`))
			return
		}

		p, ok := authenticate(w, r)
		if !ok {
			return
		}

		ctx := context.WithValue(store.WithOrg(r.Context(), p.orgID), principalKey{}, p)
		withInfo.ServeHTTP(w, r.WithContext(ctx))
	})
}

func Info(r *web.Request) *web.Response {
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	base := scheme + "://" + r.Host
	return web.JSON(map[string]any{
		"endpoint": base + "/mcp",
		"version":  brand.Version,
	})
}

func principalOf(info *sdkauth.TokenInfo) *principal {
	if info == nil {
		return nil
	}
	p, _ := info.Extra[principalExtra].(*principal)
	return p
}

func originAllowed(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	host := u.Hostname()
	return strings.EqualFold(u.Host, r.Host) || (u.Scheme == "http" && (host == "localhost" || host == "127.0.0.1" || host == "::1"))
}

func authenticate(w http.ResponseWriter, r *http.Request) (*principal, bool) {
	scheme, raw, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	raw = strings.TrimSpace(raw)
	if !strings.EqualFold(scheme, "Bearer") || raw == "" {
		w.Header().Set("WWW-Authenticate", `Bearer realm="dokyr"`)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"unauthorized","message":"sign in to continue"}`))
		return nil, false
	}

	st := services.Store(r.Context())
	accounts := services.Accounts(r.Context())
	hash := panelauth.HashToken(raw)

	if tok, u, err := st.APITokenUser(r.Context(), hash); err == nil {
		acting, orgID, err := accounts.ActAs(r.Context(), u, tok.OrgID)
		if err == nil {
			_ = st.TouchAPIToken(r.Context(), tok.ID)
			return &principal{user: acting, orgID: orgID}, true
		}
	}

	if grant, u, err := st.OAuthAccess(r.Context(), hash); err == nil {
		acting, orgID, err := accounts.ActAs(r.Context(), u, grant.OrgID)
		if err == nil {
			_ = st.TouchOAuthGrant(r.Context(), grant.ID)
			return &principal{
				user:     acting,
				orgID:    orgID,
				readOnly: grant.Scope == store.OAuthScopeRead,
			}, true
		}
	}

	w.Header().Set("WWW-Authenticate", `Bearer realm="dokyr", error="invalid_token"`)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte(`{"error":"unauthorized","message":"invalid, expired or revoked token"}`))
	return nil, false
}

type panelCaller struct{}

func (c *panelCaller) Call(ctx context.Context, caller *sdkauth.TokenInfo, req mcpserver.Request) mcpserver.Response {
	p := principalOf(caller)
	if p == nil {
		return jsonResponse(http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
	}
	if p.readOnly && req.Method != http.MethodGet && req.Method != http.MethodHead {
		return jsonResponse(http.StatusForbidden, map[string]string{"error": "read_only", "message": "token has read-only scope"})
	}

	st := services.Store(store.WithOrg(ctx, p.orgID))
	scoped := store.WithOrg(ctx, p.orgID)

	switch {
	case req.Method == http.MethodGet && req.Path == "/api/projects":
		list, err := st.ListProjects(scoped)
		if err != nil {
			return jsonResponse(http.StatusInternalServerError, map[string]string{"error": err.Error()})
		}
		return jsonResponse(http.StatusOK, list)
	case req.Method == http.MethodGet && req.Path == "/api/databases":
		list, err := st.ListDBInstances(scoped)
		if err != nil {
			return jsonResponse(http.StatusInternalServerError, map[string]string{"error": err.Error()})
		}
		return jsonResponse(http.StatusOK, list)
	case req.Method == http.MethodGet && req.Path == "/api/meta":
		return jsonResponse(http.StatusOK, map[string]any{"version": brand.Version, "api_version": 1, "brand": brand.Name})
	default:
		if errors.Is(ctx.Err(), context.Canceled) {
			return jsonResponse(http.StatusRequestTimeout, map[string]string{"error": "cancelled"})
		}
		return jsonResponse(http.StatusNotFound, map[string]string{"error": "not_found"})
	}
}

func jsonResponse(status int, payload any) mcpserver.Response {
	b, _ := json.Marshal(payload)
	return mcpserver.Response{
		Status:      status,
		ContentType: "application/json",
		Body:        b,
	}
}
