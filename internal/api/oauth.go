package api

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"panel/internal/auth"
	"panel/internal/brand"
	"panel/internal/store"
)

// The panel is its own OAuth 2.1 authorization server for the MCP endpoint, so an AI
// client (Claude, ChatGPT, VS Code, Cursor…) connects with a URL and a click instead of
// a pasted API token:
//
//  1. The client calls /mcp without a token and gets a 401 naming the protected
//     resource metadata (RFC 9728), which names this panel as the authorization server
//     (RFC 8414 metadata at /.well-known/oauth-authorization-server).
//  2. The client identifies itself by the https URL of its metadata document (Client ID
//     Metadata Documents, preferred) or registers itself at /oauth/register (RFC 7591).
//  3. The browser opens /oauth/authorize (a page of the web app). The signed-in user
//     sees which application asks and where it sends them back, picks full or read-only
//     access, and approves: POST /api/oauth/authorize answers the redirect with a code.
//  4. The client exchanges the code and its PKCE verifier at /oauth/token for an access
//     token (1 hour) and a refresh token (30 days, rotated on each use).
//
// Access tokens are bound to the MCP endpoint (RFC 8707) and accepted nowhere else; the
// API keeps its own tokens. A grant carries its user's role like an API token does, and
// the user revokes it under API tokens → Connected apps.

const (
	oauthCodeTTL       = 5 * time.Minute
	oauthCodesMax      = 1000
	oauthAccessTTL     = time.Hour
	oauthRefreshTTL    = 30 * 24 * time.Hour
	oauthClientsMax    = 500
	oauthMetadataTTL   = 24 * time.Hour
	oauthMetadataLimit = 64 << 10
	oauthNameMax       = 64
	oauthRedirectsMax  = 10

	// Prefixes make a leaked token easy to recognise (and to match in secret scanners).
	oauthAccessPrefix  = brand.Slug + "_oat_"
	oauthRefreshPrefix = brand.Slug + "_ort_"

	// The scopes a client may ask for. Asking for none means both; the user may still
	// grant read only.
	scopeMCPRead  = "mcp:read"
	scopeMCPWrite = "mcp:write"

	mcpPath = "/mcp"
)

// oauthIssuer is the panel's public origin, the issuer of its tokens. OAuth needs the
// panel on its HTTPS domain (or on localhost in development): an address that is not
// configured could otherwise pick where codes go.
func (s *Server) oauthIssuer(r *http.Request) (string, bool) {
	origin, err := s.loginOrigin(r)
	return origin, err == nil
}

// ---- discovery ----

func (s *Server) handleProtectedResourceMetadata(w http.ResponseWriter, r *http.Request) {
	allowAnyOrigin(w)
	issuer, ok := s.oauthIssuer(r)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "sign-in with OAuth needs the panel on its HTTPS domain")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"resource":                 issuer + mcpPath,
		"authorization_servers":    []string{issuer},
		"scopes_supported":         []string{scopeMCPRead, scopeMCPWrite},
		"bearer_methods_supported": []string{"header"},
		"resource_name":            brand.Name,
	})
}

func (s *Server) handleAuthorizationServerMetadata(w http.ResponseWriter, r *http.Request) {
	allowAnyOrigin(w)
	issuer, ok := s.oauthIssuer(r)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "sign-in with OAuth needs the panel on its HTTPS domain")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                     issuer,
		"authorization_endpoint":                     issuer + "/oauth/authorize",
		"token_endpoint":                             issuer + "/oauth/token",
		"registration_endpoint":                      issuer + "/oauth/register",
		"revocation_endpoint":                        issuer + "/oauth/revoke",
		"scopes_supported":                           []string{scopeMCPRead, scopeMCPWrite},
		"response_types_supported":                   []string{"code"},
		"response_modes_supported":                   []string{"query"},
		"grant_types_supported":                      []string{"authorization_code", "refresh_token"},
		"token_endpoint_auth_methods_supported":      []string{"none"},
		"revocation_endpoint_auth_methods_supported": []string{"none"},
		"code_challenge_methods_supported":           []string{"S256"},
		"client_id_metadata_document_supported":      true,
	})
}

// allowAnyOrigin lets browser-based clients read public, credential-free OAuth answers.
func allowAnyOrigin(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, MCP-Protocol-Version")
	h.Set("Access-Control-Max-Age", "600")
}

// corsPreflight answers OPTIONS for the public OAuth endpoints and passes the rest on.
func corsPreflight(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		allowAnyOrigin(w)
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next(w, r)
	}
}

// ---- clients ----

// validRedirectURI accepts what RFC 8252 and the MCP clients use: https URLs, http on a
// loopback address (native apps listening on a port), and private-use schemes
// (cursor://…). Never a fragment, credentials, or a scheme that runs code.
func validRedirectURI(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Fragment != "" || u.User != nil || len(raw) > 2048 {
		return false
	}
	switch scheme := strings.ToLower(u.Scheme); scheme {
	case "https":
		return u.Host != ""
	case "http":
		return isLoopbackHost(u.Hostname())
	case "", "javascript", "data", "file", "vbscript", "blob", "about", "ws", "wss", "ftp":
		return false
	default:
		return u.Opaque == "" || strings.HasPrefix(u.Opaque, "/")
	}
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsLoopback()
}

// redirectMatches compares a requested redirect URI with a registered one exactly, except
// that the port of a loopback http URI may differ (RFC 8252 §7.3): a native client gets a
// free port each time it listens.
func redirectMatches(registered, requested string) bool {
	if registered == requested {
		return true
	}
	a, errA := url.Parse(registered)
	b, errB := url.Parse(requested)
	if errA != nil || errB != nil || a.Scheme != "http" || b.Scheme != "http" || !isLoopbackHost(a.Hostname()) {
		return false
	}
	return a.Hostname() == b.Hostname() && a.Path == b.Path && a.RawQuery == b.RawQuery
}

// cleanName makes a client-supplied name safe to show and to store.
func cleanName(raw, fallback string) string {
	name := strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, raw))
	if utf8.RuneCountInString(name) > oauthNameMax {
		name = string([]rune(name)[:oauthNameMax])
	}
	if name == "" {
		return fallback
	}
	return name
}

// handleOAuthRegister is dynamic client registration (RFC 7591). Clients are public:
// no secret is issued, PKCE is the proof. Open to anyone, so rate limited and capped.
func (s *Server) handleOAuthRegister(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ClientName              string   `json:"client_name"`
		RedirectURIs            []string `json:"redirect_uris"`
		GrantTypes              []string `json:"grant_types"`
		ResponseTypes           []string `json:"response_types"`
		TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil { // unknown fields are allowed here (RFC 7591 §2)
		oauthError(w, http.StatusBadRequest, "invalid_client_metadata", "the body must be a JSON object")
		return
	}
	if len(in.RedirectURIs) == 0 || len(in.RedirectURIs) > oauthRedirectsMax {
		oauthError(w, http.StatusBadRequest, "invalid_redirect_uri", "give between 1 and 10 redirect_uris")
		return
	}
	for _, u := range in.RedirectURIs {
		if !validRedirectURI(u) {
			oauthError(w, http.StatusBadRequest, "invalid_redirect_uri", "redirect URIs must be https, http on a loopback address, or a private-use scheme")
			return
		}
	}
	for _, g := range in.GrantTypes {
		if g != "authorization_code" && g != "refresh_token" {
			oauthError(w, http.StatusBadRequest, "invalid_client_metadata", "only the authorization_code and refresh_token grants are supported")
			return
		}
	}
	if n, err := s.store.CountOAuthClients(r.Context()); err != nil {
		s.internal(w, "count oauth clients", err)
		return
	} else if n >= oauthClientsMax {
		oauthError(w, http.StatusBadRequest, "invalid_client_metadata", "this panel has too many registered clients")
		return
	}
	c, err := s.store.SaveOAuthClient(r.Context(), store.OAuthClient{
		ID: "dyn_" + auth.NewToken(), Name: cleanName(in.ClientName, "Unnamed application"), RedirectURIs: in.RedirectURIs,
	})
	if err != nil {
		s.internal(w, "register oauth client", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"client_id":                  c.ID,
		"client_id_issued_at":        c.CreatedAt.Unix(),
		"client_name":                c.Name,
		"redirect_uris":              c.RedirectURIs,
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	})
}

// isMetadataClientID tells a Client ID Metadata Document URL from a registered ID.
func isMetadataClientID(id string) bool {
	u, err := url.Parse(id)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.Path != "" && u.Path != "/" &&
		u.User == nil && u.Fragment == "" && len(id) <= 2048
}

// oauthClient finds a client by ID. A metadata URL is fetched (and cached a day) when
// fetch is true; the token endpoint only reads the cache, filled at authorization.
func (s *Server) oauthClient(ctx context.Context, clientID string, fetch bool) (store.OAuthClient, error) {
	c, err := s.store.GetOAuthClient(ctx, clientID)
	if err == nil && (!c.MetadataURL || !fetch || time.Since(c.UpdatedAt) < oauthMetadataTTL) {
		return c, nil
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return store.OAuthClient{}, err
	}
	if !fetch || !isMetadataClientID(clientID) {
		return store.OAuthClient{}, store.ErrNotFound
	}
	doc, err := s.fetchClientMetadata(ctx, clientID)
	if err != nil {
		return store.OAuthClient{}, err
	}
	return s.store.SaveOAuthClient(ctx, doc)
}

var errClientMetadata = errors.New("the application's metadata document could not be used")

// fetchClientMetadata reads a Client ID Metadata Document. The URL comes from whoever
// opened the authorization page, so the fetch reaches public addresses only, follows no
// redirect, and reads a small JSON document within a few seconds.
func (s *Server) fetchClientMetadata(ctx context.Context, clientID string) (store.OAuthClient, error) {
	client := s.authHTTPClient
	if client == nil {
		client = publicHTTPClient()
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, clientID, nil)
	if err != nil {
		return store.OAuthClient{}, errClientMetadata
	}
	req.Header.Set("Accept", "application/json")
	res, err := client.Do(req)
	if err != nil {
		s.log.Warn("client metadata", "client_id", clientID, "error", err)
		return store.OAuthClient{}, errClientMetadata
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return store.OAuthClient{}, errClientMetadata
	}
	var doc struct {
		ClientID     string   `json:"client_id"`
		ClientName   string   `json:"client_name"`
		RedirectURIs []string `json:"redirect_uris"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, oauthMetadataLimit)).Decode(&doc); err != nil ||
		doc.ClientID != clientID || len(doc.RedirectURIs) == 0 || len(doc.RedirectURIs) > oauthRedirectsMax {
		return store.OAuthClient{}, errClientMetadata
	}
	for _, u := range doc.RedirectURIs {
		if !validRedirectURI(u) {
			return store.OAuthClient{}, errClientMetadata
		}
	}
	host, _ := url.Parse(clientID)
	return store.OAuthClient{ID: clientID, Name: cleanName(doc.ClientName, host.Hostname()), RedirectURIs: doc.RedirectURIs, MetadataURL: true}, nil
}

// publicHTTPClient connects to public addresses only, checked on the address actually
// dialled, so a name that resolves to a private address is refused too.
func publicHTTPClient() *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		ip, err := netip.ParseAddr(host)
		if err != nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Unmap().IsLoopback() || ip.IsLinkLocalUnicast() {
			return errors.New("refusing to connect to a non-public address")
		}
		return nil
	}}
	return &http.Client{
		Timeout:       5 * time.Second,
		Transport:     &http.Transport{DialContext: dialer.DialContext, TLSHandshakeTimeout: 5 * time.Second, Proxy: nil},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// ---- authorization ----

// oauthCode is an approval waiting for its exchange.
type oauthCode struct {
	// orgID: where the approval was given, and where the grant acts.
	clientID, redirectURI, userID, orgID, challenge, scope, resource string
	expires                                                          time.Time
}

// oauthCodes holds pending approvals by the hash of their code, in memory: they live a
// few minutes, and a restart only means approving again.
type oauthCodes struct {
	mu sync.Mutex
	m  map[string]oauthCode
}

func (c *oauthCodes) add(hash string, code oauthCode) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	for k, v := range c.m {
		if now.After(v.expires) {
			delete(c.m, k)
		}
	}
	if len(c.m) >= oauthCodesMax {
		return false
	}
	if c.m == nil {
		c.m = map[string]oauthCode{}
	}
	c.m[hash] = code
	return true
}

// take removes and returns a code's approval: a code works once, whatever comes of it.
func (c *oauthCodes) take(hash string) (oauthCode, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	code, ok := c.m[hash]
	delete(c.m, hash)
	return code, ok && time.Now().Before(code.expires)
}

// authorizeRequest is what the client put in the authorization link, as the web app
// passes it on.
type authorizeRequest struct {
	ResponseType        string `json:"response_type"`
	ClientID            string `json:"client_id"`
	RedirectURI         string `json:"redirect_uri"`
	State               string `json:"state"`
	Scope               string `json:"scope"`
	CodeChallenge       string `json:"code_challenge"`
	CodeChallengeMethod string `json:"code_challenge_method"`
	Resource            string `json:"resource"`
}

// checked is a request found valid: the client, and the scope the client may get.
type checked struct {
	client   store.OAuthClient
	scope    string // store.OAuthScopeRead or store.OAuthScopeWrite
	resource string
}

// problem is why a request cannot go on. Until the redirect URI is known to be the
// client's, the browser must not be sent there: those problems are shown on the page, by
// reason (the web app words them in the user's language).
type problem struct {
	reason   string // for the page: needs_https, unknown_client, redirect_mismatch, internal
	message  string // for the client, in the redirect
	redirect bool   // send the user back to the client with this error
	code     string // OAuth error code for that redirect
}

func (s *Server) checkAuthorize(r *http.Request, in authorizeRequest) (checked, *problem) {
	issuer, ok := s.oauthIssuer(r)
	if !ok {
		return checked{}, &problem{reason: "needs_https"}
	}
	client, err := s.oauthClient(r.Context(), in.ClientID, true)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) || errors.Is(err, errClientMetadata) {
			return checked{}, &problem{reason: "unknown_client"}
		}
		s.log.Error("oauth client", "error", err)
		return checked{}, &problem{reason: "internal"}
	}
	if !slices.ContainsFunc(client.RedirectURIs, func(u string) bool { return redirectMatches(u, in.RedirectURI) }) {
		return checked{}, &problem{reason: "redirect_mismatch"}
	}
	// From here on the redirect URI is the client's own: errors go back to it.
	back := func(code, msg string) (checked, *problem) {
		return checked{}, &problem{message: msg, redirect: true, code: code}
	}
	if in.ResponseType != "code" {
		return back("unsupported_response_type", "only the authorization code flow is supported")
	}
	if in.CodeChallengeMethod != "S256" || !cliChallengeRe.MatchString(in.CodeChallenge) {
		return back("invalid_request", "a PKCE code challenge with the S256 method is required")
	}
	if len(in.State) > 512 {
		return back("invalid_request", "the state is too long")
	}
	resource := issuer + mcpPath
	if in.Resource != "" && strings.TrimSuffix(in.Resource, "/") != resource {
		return back("invalid_target", "this panel only issues tokens for its MCP endpoint, "+resource)
	}
	scope, ok := grantScope(in.Scope)
	if !ok {
		return back("invalid_scope", "the scopes are mcp:read and mcp:write")
	}
	return checked{client: client, scope: scope, resource: resource}, nil
}

// grantScope maps requested scopes to what a grant holds. No scope asks for everything
// the server offers, as the MCP specification lets clients do.
func grantScope(requested string) (string, bool) {
	fields := strings.Fields(requested)
	write := len(fields) == 0
	for _, f := range fields {
		switch f {
		case scopeMCPWrite:
			write = true
		case scopeMCPRead:
		default:
			return "", false
		}
	}
	if write {
		return store.OAuthScopeWrite, true
	}
	return store.OAuthScopeRead, true
}

func scopeString(scope string) string {
	if scope == store.OAuthScopeWrite {
		return scopeMCPRead + " " + scopeMCPWrite
	}
	return scopeMCPRead
}

// errorRedirect is the client's redirect URI carrying an OAuth error.
func errorRedirect(redirectURI, state, code, description, issuer string) string {
	q := url.Values{"error": {code}, "error_description": {description}}
	return withQuery(redirectURI, q, state, issuer)
}

func withQuery(redirectURI string, q url.Values, state, issuer string) string {
	if state != "" {
		q.Set("state", state)
	}
	if issuer != "" {
		q.Set("iss", issuer) // RFC 9207: tells the client which server answered
	}
	u, _ := url.Parse(redirectURI)
	existing := u.Query()
	for k, v := range q {
		existing[k] = v
	}
	u.RawQuery = existing.Encode()
	return u.String()
}

// handleOAuthAuthorizeCheck tells the consent page what it is about to approve, or why
// it cannot. Session only, like the approval itself.
func (s *Server) handleOAuthAuthorizeCheck(w http.ResponseWriter, r *http.Request) {
	var in authorizeRequest
	if !readJSON(w, r, &in) {
		return
	}
	c, p := s.checkAuthorize(r, in)
	if p != nil {
		out := map[string]any{"error": p.reason}
		if p.redirect {
			out["error"] = p.code
			issuer, _ := s.oauthIssuer(r)
			out["redirect"] = errorRedirect(in.RedirectURI, in.State, p.code, p.message, issuer)
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	target, _ := url.Parse(in.RedirectURI)
	writeJSON(w, http.StatusOK, map[string]any{
		"client_name":   c.client.Name,
		"client_id":     c.client.ID,
		"verified":      c.client.MetadataURL, // the name comes from a document on the client's own domain
		"redirect_host": target.Scheme + "://" + target.Host,
		"scope":         c.scope,
		"role":          userFrom(r.Context()).Role,
	})
}

// handleOAuthAuthorize is the user's answer on the consent page. It answers the address
// to send the browser to: the client's redirect URI with a code, or with access_denied.
func (s *Server) handleOAuthAuthorize(w http.ResponseWriter, r *http.Request) {
	var in struct {
		authorizeRequest
		Approve  bool `json:"approve"`
		ReadOnly bool `json:"read_only"` // the user narrows a write request to read only
	}
	if !readJSON(w, r, &in) {
		return
	}
	issuer, _ := s.oauthIssuer(r)
	c, p := s.checkAuthorize(r, in.authorizeRequest)
	switch {
	case p != nil && !p.redirect:
		writeError(w, http.StatusUnprocessableEntity, p.reason, "this authorization request is not valid")
		return
	case p != nil:
		writeJSON(w, http.StatusOK, map[string]string{"redirect": errorRedirect(in.RedirectURI, in.State, p.code, p.message, issuer)})
		return
	case !in.Approve:
		writeJSON(w, http.StatusOK, map[string]string{"redirect": errorRedirect(in.RedirectURI, in.State, "access_denied", "the user denied access", issuer)})
		return
	}
	scope := c.scope
	if in.ReadOnly {
		scope = store.OAuthScopeRead
	}
	code := auth.NewToken()
	pending := oauthCode{clientID: c.client.ID, redirectURI: in.RedirectURI, userID: userFrom(r.Context()).ID,
		orgID: store.OrgFrom(r.Context()), challenge: in.CodeChallenge, scope: scope, resource: c.resource, expires: time.Now().Add(oauthCodeTTL)}
	if !s.oauthCodes.add(auth.HashToken(code), pending) {
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many attempts, try again later")
		return
	}
	s.audit(r, "oauth.authorize", "oauth_client", c.client.ID, c.client.Name, scopeString(scope))
	writeJSON(w, http.StatusOK, map[string]string{"redirect": withQuery(in.RedirectURI, url.Values{"code": {code}}, in.State, issuer)})
}

// ---- tokens ----

// oauthError answers an OAuth error body (RFC 6749 §5.2).
func oauthError(w http.ResponseWriter, status int, code, description string) {
	writeJSON(w, status, map[string]string{"error": code, "error_description": description})
}

func newOAuthTokens() (access, refresh string, t store.OAuthTokens) {
	access, refresh = oauthAccessPrefix+auth.NewToken(), oauthRefreshPrefix+auth.NewToken()
	now := time.Now()
	return access, refresh, store.OAuthTokens{
		AccessHash: auth.HashToken(access), AccessExpiresAt: now.Add(oauthAccessTTL),
		RefreshHash: auth.HashToken(refresh), RefreshExpiresAt: now.Add(oauthRefreshTTL),
	}
}

func writeTokens(w http.ResponseWriter, access, refresh, scope string) {
	w.Header().Set("Pragma", "no-cache")
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token":  access,
		"token_type":    "Bearer",
		"expires_in":    int(oauthAccessTTL.Seconds()),
		"refresh_token": refresh,
		"scope":         scopeString(scope),
	})
}

// handleOAuthToken exchanges a code or a refresh token. Public clients: the PKCE verifier
// and the refresh token are the proof, the client ID only has to match.
func (s *Server) handleOAuthToken(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request", "the body must be form-encoded")
		return
	}
	clientID := r.PostForm.Get("client_id")
	if clientID == "" {
		oauthError(w, http.StatusUnauthorized, "invalid_client", "client_id is required")
		return
	}
	issuer, ok := s.oauthIssuer(r)
	if !ok {
		oauthError(w, http.StatusBadRequest, "invalid_request", "open the panel on its HTTPS domain")
		return
	}
	if res := r.PostForm.Get("resource"); res != "" && strings.TrimSuffix(res, "/") != issuer+mcpPath {
		oauthError(w, http.StatusBadRequest, "invalid_target", "this panel only issues tokens for "+issuer+mcpPath)
		return
	}
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		s.exchangeCode(w, r, clientID)
	case "refresh_token":
		s.refreshTokens(w, r, clientID)
	default:
		oauthError(w, http.StatusBadRequest, "unsupported_grant_type", "use authorization_code or refresh_token")
	}
}

func (s *Server) exchangeCode(w http.ResponseWriter, r *http.Request, clientID string) {
	invalid := func() {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "the code is not valid, has expired or was already used")
	}
	code, ok := s.oauthCodes.take(auth.HashToken(r.PostForm.Get("code")))
	if !ok || code.clientID != clientID || code.redirectURI != r.PostForm.Get("redirect_uri") {
		invalid()
		return
	}
	verifier := r.PostForm.Get("code_verifier")
	sum := sha256.Sum256([]byte(verifier))
	if len(verifier) < 43 || len(verifier) > 128 ||
		subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(code.challenge)) != 1 {
		invalid()
		return
	}
	access, refresh, t := newOAuthTokens()
	g, err := s.store.CreateOAuthGrant(store.WithOrg(r.Context(), code.orgID), clientID, code.userID, code.scope, code.resource, t)
	if errors.Is(err, store.ErrNotFound) {
		invalid()
		return
	}
	if err != nil { // the user or the client may have gone meanwhile: a foreign key fails
		s.log.Error("create oauth grant", "error", err)
		invalid()
		return
	}
	s.log.Info("oauth grant", "client", g.ClientName, "user", g.UserID, "scope", g.Scope)
	writeTokens(w, access, refresh, g.Scope)
}

func (s *Server) refreshTokens(w http.ResponseWriter, r *http.Request, clientID string) {
	access, refresh, t := newOAuthTokens()
	g, err := s.store.RotateOAuthGrant(r.Context(), clientID, auth.HashToken(r.PostForm.Get("refresh_token")), t)
	switch {
	case errors.Is(err, store.ErrRefreshReused):
		s.log.Warn("oauth refresh token reused; grant revoked", "client", clientID)
		oauthError(w, http.StatusBadRequest, "invalid_grant", "this refresh token was already used; connect the application again")
	case errors.Is(err, store.ErrNotFound):
		oauthError(w, http.StatusBadRequest, "invalid_grant", "the refresh token is not valid or has expired")
	case err != nil:
		s.internal(w, "refresh oauth grant", err)
	default:
		writeTokens(w, access, refresh, g.Scope)
	}
}

// handleOAuthRevoke ends a grant by one of its tokens (RFC 7009). It always answers 200.
func (s *Server) handleOAuthRevoke(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request", "the body must be form-encoded")
		return
	}
	if token := r.PostForm.Get("token"); token != "" {
		if err := s.store.RevokeOAuthToken(r.Context(), r.PostForm.Get("client_id"), auth.HashToken(token)); err != nil {
			s.internal(w, "revoke oauth token", err)
			return
		}
	}
	w.WriteHeader(http.StatusOK)
}

// ---- the user's grants ----

type grantJSON struct {
	ID         string     `json:"id"`
	ClientID   string     `json:"client_id"`
	ClientName string     `json:"client_name"`
	Scope      string     `json:"scope"`
	LastUsedAt *time.Time `json:"last_used_at"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  time.Time  `json:"expires_at"` // when it lapses unless the application refreshes it
}

func (s *Server) handleListOAuthGrants(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListOAuthGrants(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		s.internal(w, "list oauth grants", err)
		return
	}
	writeJSON(w, http.StatusOK, mapSlice(list, func(g store.OAuthGrant) grantJSON {
		return grantJSON{ID: g.ID, ClientID: g.ClientID, ClientName: g.ClientName, Scope: g.Scope,
			LastUsedAt: g.LastUsedAt, CreatedAt: g.CreatedAt, ExpiresAt: g.RefreshExpiresAt}
	}))
}

func (s *Server) handleDeleteOAuthGrant(w http.ResponseWriter, r *http.Request) {
	g, err := s.store.DeleteOAuthGrant(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"))
	if s.storeError(w, "delete oauth grant", err, "") {
		return
	}
	s.audit(r, "oauth.revoke", "oauth_client", g.ClientID, g.ClientName, "")
	w.WriteHeader(http.StatusNoContent)
}

// handleMCPInfo tells the web app where the MCP endpoint is and whether OAuth works there.
func (s *Server) handleMCPInfo(w http.ResponseWriter, r *http.Request) {
	issuer, oauth := s.oauthIssuer(r)
	base := issuer
	if !oauth {
		scheme := "http"
		if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
			scheme = "https"
		}
		base = scheme + "://" + r.Host
	}
	writeJSON(w, http.StatusOK, map[string]any{"url": base + mcpPath, "oauth": oauth, "name": brand.Slug})
}

// postOnly answers 405 to anything but POST, for paths registered without a method so
// that OPTIONS reaches the CORS preflight first.
func postOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST, OPTIONS")
			oauthError(w, http.StatusMethodNotAllowed, "invalid_request", "use POST")
			return
		}
		next(w, r)
	}
}
