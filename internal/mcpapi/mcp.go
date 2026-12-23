package mcpapi

import (
	"app/internal/auth"
	"app/internal/mcpserver"
	"app/internal/store"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	sdkauth "github.com/modelcontextprotocol/go-sdk/auth"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// principal is who an MCP request acts as.
type principal struct {
	user store.User
	// token is what audit and sessionOnly see: the API token, or a stand-in naming the
	// OAuth application, so the activity log says which agent did what.
	token    *store.APIToken
	readOnly bool   // an OAuth grant of the read scope: GET requests only
	host     string // of the MCP request, for handlers that read r.Host
	remote   string // of the MCP request, so rate limits count the real client
}

const principalExtra = "principal"

func principalFrom(ctx context.Context) *principal {
	p, _ := ctx.Value(principalKey).(*principal)
	return p
}

// mcpHandler serves /mcp: the bearer token is checked here, then the MCP transport runs
// with the principal in its token info, which every tool call hands back to mcpCaller.
func (s *Server) mcpHandler(api http.Handler) http.Handler {
	servers := mcpserver.New(s.version, &mcpCaller{s: s, api: api})
	transport := servers.Handler(func(r *http.Request) mcpserver.Access {
		p := principalOf(sdkauth.TokenInfoFromContext(r.Context()))
		if p == nil {
			return mcpserver.Access{ReadOnly: true}
		}
		return mcpserver.Access{Admin: isAdmin(p.user), ReadOnly: p.readOnly}
	})
	// The SDK's middleware puts the token info where the transport reads it; the token
	// itself was already checked, so its verifier only hands the principal over.
	withInfo := sdkauth.RequireBearerToken(func(ctx context.Context, _ string, r *http.Request) (*sdkauth.TokenInfo, error) {
		p := principalFrom(r.Context())
		if p == nil {
			return nil, sdkauth.ErrInvalidToken
		}
		scopes := []string{scopeMCPRead}
		if !p.readOnly {
			scopes = append(scopes, scopeMCPWrite)
		}
		return &sdkauth.TokenInfo{UserID: p.user.ID, Scopes: scopes, Extra: map[string]any{principalExtra: p}}, nil
	}, &sdkauth.RequireBearerTokenOptions{AllowMissingExpiration: true})(transport)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.mcpOriginAllowed(r) {
			writeError(w, http.StatusForbidden, "cross_origin", "cross-origin request blocked")
			return
		}
		p, ok := s.mcpAuthenticate(w, r)
		if !ok {
			return
		}
		withInfo.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey, p)))
	})
}

// Token answers one API call as the owner of a token that the caller has already checked.
func (s *Server) Token(user store.User, token *store.APIToken) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := &principal{user: user, token: token}
		s.recoverPanics(s.routes()).ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey, p)))
	})
}

func principalOf(info *sdkauth.TokenInfo) *principal {
	if info == nil {
		return nil
	}
	p, _ := info.Extra[principalExtra].(*principal)
	return p
}

// mcpOriginAllowed applies the MCP rule that an Origin header, when a browser sends one,
// must be validated: the panel's own origin and local development tools only.
func (s *Server) mcpOriginAllowed(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Host, r.Host) || (u.Scheme == "http" && isLoopbackHost(u.Hostname()))
}

// mcpAuthenticate resolves the bearer token of an MCP request. Without a valid one it
// answers 401 with the challenge that starts the OAuth flow (RFC 9728), or, where the
// panel has no HTTPS domain, a plain one: the client then needs an API token.
func (s *Server) mcpAuthenticate(w http.ResponseWriter, r *http.Request) (*principal, bool) {
	scheme, raw, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	raw = strings.TrimSpace(raw)
	if !strings.EqualFold(scheme, "Bearer") || raw == "" {
		s.mcpChallenge(w, r, "", "sign in to continue")
		return nil, false
	}
	p, err := s.bearerPrincipal(r, raw)
	if errors.Is(err, store.ErrNotFound) {
		s.mcpChallenge(w, r, "invalid_token", "invalid, expired or revoked token")
		return nil, false
	}
	if err != nil {
		s.internal(w, "mcp token", err)
		return nil, false
	}
	p.host, p.remote = r.Host, r.RemoteAddr
	return p, true
}

// bearerPrincipal looks a token up as an API token, then as an OAuth access token.
func (s *Server) bearerPrincipal(r *http.Request, raw string) (*principal, error) {
	hash := auth.HashToken(raw)
	ctx := r.Context()
	t, u, err := s.store.APITokenUser(ctx, hash)
	if err == nil {
		if u, _, err = s.accounts.ActAs(ctx, u, t.OrgID); err != nil {
			return nil, err
		}
		if err := s.store.TouchAPIToken(ctx, t.ID); err != nil {
			s.log.Error("api token touch", "error", err)
		}
		return &principal{user: u, token: &t}, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	g, u, err := s.store.OAuthAccess(ctx, hash)
	if err != nil {
		return nil, err
	}
	// The token is bound to this endpoint at this address (RFC 8707): one issued while
	// the panel answered on another domain is not accepted.
	if issuer, ok := s.oauthIssuer(r); !ok || g.Resource != issuer+mcpPath {
		return nil, store.ErrNotFound
	}
	if u, _, err = s.accounts.ActAs(ctx, u, g.OrgID); err != nil {
		return nil, err
	}
	if err := s.store.TouchOAuthGrant(ctx, g.ID); err != nil {
		s.log.Error("oauth grant touch", "error", err)
	}
	stand := &store.APIToken{ID: g.ID, OrgID: g.OrgID, UserID: u.ID, Name: g.ClientName + " via MCP", CreatedAt: g.CreatedAt}
	return &principal{user: u, token: stand, readOnly: g.Scope != store.OAuthScopeWrite}, nil
}

func (s *Server) mcpChallenge(w http.ResponseWriter, r *http.Request, errCode, message string) {
	params := []string{`realm="` + mcpPath + `"`}
	if errCode != "" {
		params = append(params, `error="`+errCode+`"`)
	}
	if issuer, ok := s.oauthIssuer(r); ok {
		params = append(params, `resource_metadata="`+issuer+`/.well-known/oauth-protected-resource`+mcpPath+`"`,
			`scope="`+scopeMCPRead+" "+scopeMCPWrite+`"`)
	}
	w.Header().Set("WWW-Authenticate", "Bearer "+strings.Join(params, ", "))
	writeError(w, http.StatusUnauthorized, "unauthorized", message)
}

// mcpCaller runs MCP tool calls as API requests, in-process, through the same handlers
// the web app and API clients reach.
type mcpCaller struct {
	s   *Server
	api http.Handler
}

func (c *mcpCaller) Call(ctx context.Context, info *sdkauth.TokenInfo, req mcpserver.Request) mcpserver.Response {
	p := principalOf(info)
	if p == nil {
		return errorResponse(http.StatusUnauthorized, "unauthorized", "sign in to continue")
	}
	if p.readOnly && req.Method != http.MethodGet {
		return errorResponse(http.StatusForbidden, "insufficient_scope", "this connection is read only")
	}
	if !strings.HasPrefix(req.Path, "/api/") {
		return errorResponse(http.StatusNotFound, "not_found", "no such endpoint")
	}
	var body []byte
	if req.Body != nil {
		var err error
		if body, err = json.Marshal(req.Body); err != nil {
			return errorResponse(http.StatusBadRequest, "bad_request", "the body could not be encoded")
		}
	}
	// Bound generic API requests to streaming endpoints as well.
	if req.Stream == 0 && strings.HasSuffix(req.Path, "/stream") {
		req.Stream = 2 * time.Second
	}
	if req.Stream > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, req.Stream)
		defer cancel()
	}
	u := url.URL{Path: req.Path, RawQuery: req.Query.Encode()}
	r, err := http.NewRequestWithContext(context.WithValue(ctx, principalKey, p), req.Method, u.String(), bytes.NewReader(body))
	if err != nil {
		return errorResponse(http.StatusBadRequest, "bad_request", "the request could not be built")
	}
	r.Host, r.RemoteAddr = p.host, p.remote
	r = r.WithContext(context.WithValue(r.Context(), toolKey, req.Tool))
	r.Header.Set("Accept", "application/json")
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	rec := &recorder{header: http.Header{}, status: http.StatusOK}
	c.api.ServeHTTP(rec, r)
	return mcpserver.Response{Status: rec.status, ContentType: rec.header.Get("Content-Type"), Body: rec.body.Bytes()}
}

func errorResponse(status int, code, message string) mcpserver.Response {
	var b errorBody
	b.Error.Code, b.Error.Message = code, message
	body, _ := json.Marshal(b)
	return mcpserver.Response{Status: status, ContentType: "application/json", Body: body}
}

// recorder collects a response in memory. It can flush, so streaming handlers run as
// they do for a browser until the request's context ends them.
type recorder struct {
	header      http.Header
	body        bytes.Buffer
	status      int
	wroteHeader bool
}

func (r *recorder) Header() http.Header { return r.header }

func (r *recorder) WriteHeader(status int) {
	if !r.wroteHeader {
		r.status, r.wroteHeader = status, true
	}
}

func (r *recorder) Write(b []byte) (int, error) {
	r.WriteHeader(http.StatusOK)
	if r.body.Len() > 4<<20 { // a stream that never ends must not fill memory
		return 0, errors.New("response too large")
	}
	return r.body.Write(b)
}

func (r *recorder) Flush() {}
