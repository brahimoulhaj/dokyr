package api

import (
	"bufio"
	"context"
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"panel/internal/account"
	"panel/internal/auth"
	"panel/internal/brand"
	"panel/internal/i18n"
	"panel/internal/proxy"
	"panel/internal/store"
)

// deployHookPath is followed by an app's webhook token.
const deployHookPath = "/api/hooks/deploy/"

type ctxKey int

const (
	userKey ctxKey = iota
	tokenKey
	// principalKey carries who an in-process API request from an MCP tool acts as. Only
	// mcpCaller sets it, on requests it builds itself; nothing from the network reaches
	// a context value.
	principalKey
)

func userFrom(ctx context.Context) store.User {
	u, _ := ctx.Value(userKey).(store.User)
	return u
}

// tokenFrom is the API token the request was authenticated with; nil for a browser session.
func tokenFrom(ctx context.Context) *store.APIToken {
	t, _ := ctx.Value(tokenKey).(*store.APIToken)
	return t
}

type statusWriter struct {
	http.ResponseWriter
	status int
	lang   string // what the request asked for; errors are written in it
}

// Language is the language of the request this response answers.
func (w *statusWriter) Language() string { return w.lang }

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// Unwrap lets http.ResponseController reach Flush on the underlying writer (needed for SSE).
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.status = http.StatusSwitchingProtocols
	return http.NewResponseController(w.ResponseWriter).Hijack()
}

// logRequests logs API calls; static asset hits are skipped to keep the log readable.
func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK, lang: i18n.FromRequest(r)}
		next.ServeHTTP(sw, r)
		if (strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api/health") || r.URL.Path == mcpPath ||
			strings.HasPrefix(r.URL.Path, "/oauth/") {
			path := r.URL.Path
			if strings.HasPrefix(path, deployHookPath) { // the rest of the path is the credential
				path = deployHookPath + "[token]"
			}
			s.log.Info("request", "method", r.Method, "path", path, "status", sw.status,
				"ms", time.Since(start).Milliseconds(), "ip", s.clientIP(r))
		}
	})
}

func (s *Server) recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				s.log.Error("panic", "error", v, "path", r.URL.Path, "stack", string(debug.Stack()))
				writeError(w, http.StatusInternalServerError, "internal", "internal server error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		// Over HTTPS only, and for this hostname alone: http://<server-ip> keeps working.
		if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
			h.Set("Strict-Transport-Security", "max-age=15552000")
		}
		// API answers are data, never a page. Adminer, proxied under the same prefix, is
		// one and brings its own scripts.
		if strings.HasPrefix(r.URL.Path, "/api/") && !strings.Contains(r.URL.Path, "/adminer/") {
			h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		}
		next.ServeHTTP(w, r)
	})
}

// sameOrigin blocks cross-site writes to the cookie-authenticated API (CSRF).
// Browsers send Sec-Fetch-Site and Origin on such requests; non-browser clients send
// neither and are let through, since they cannot carry a victim's cookie.
// Token-authenticated webhooks under /api/hooks/ are exempt.
func sameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		safe := r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions
		if safe || !strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/api/hooks/") {
			next.ServeHTTP(w, r)
			return
		}
		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
			writeError(w, http.StatusForbidden, "cross_origin", "cross-origin request blocked")
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || u.Host != r.Host {
				writeError(w, http.StatusForbidden, "cross_origin", "cross-origin request blocked")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// orgHeader names the organisation a request signed in with a browser session acts in.
// The web app keeps it in a cookie instead (orgCookie), which also reaches what a page
// opens by URL: event streams, terminals, Adminer, downloads. The header wins. Tokens
// and connected applications act in their own organisation and ignore both.
const orgHeader = "X-Org"

// orgCookie is the organisation the web app last switched to.
func orgCookie() string { return brand.Slug + "_org" }

// requireAuth resolves the request to a user or answers 401. An "Authorization: Bearer"
// header is an API token and takes precedence; otherwise the session cookie is used.
// Then it settles the organisation the request acts in and the user's role there, and
// checks that what the request names belongs to it (scope.go).
func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if p := principalFrom(r.Context()); p != nil {
			// An MCP tool call: authenticated at /mcp, and treated as its token.
			s.enter(w, r, p.user, p.token, next)
			return
		}
		if h := r.Header.Get("Authorization"); h != "" {
			s.tokenAuth(w, r, h, next)
			return
		}
		c, err := r.Cookie(brand.SessionCookie())
		if err != nil || c.Value == "" {
			writeError(w, http.StatusUnauthorized, "unauthorized", "sign in to continue")
			return
		}
		u, err := s.accounts.SessionUser(r.Context(), c.Value)
		if err != nil {
			if err != store.ErrNotFound {
				s.log.Error("session lookup", "error", err)
			}
			writeError(w, http.StatusUnauthorized, "unauthorized", "sign in to continue")
			return
		}
		if err := s.store.TouchSession(r.Context(), auth.HashToken(c.Value), s.browserSessionDetails(r)); err != nil {
			s.log.Error("session activity", "error", err)
		}
		s.enter(w, r, u, nil, next)
	}
}

// enter runs next as u, in the organisation of the token or, for a browser, the one the
// request names (their first by default), with u's role in it.
func (s *Server) enter(w http.ResponseWriter, r *http.Request, u store.User, token *store.APIToken, next http.HandlerFunc) {
	ctx := r.Context()
	org, fromCookie := "", false
	if token != nil {
		org = token.OrgID
	} else if org = r.Header.Get(orgHeader); org == "" {
		if c, err := r.Cookie(orgCookie()); err == nil {
			org, fromCookie = c.Value, true
		}
	}
	acting, org, err := s.actAs(ctx, u, org)
	if fromCookie && errors.Is(err, store.ErrNotFound) {
		// A cookie left from an organisation they have since left: their first one.
		acting, org, err = s.actAs(ctx, u, "")
	}
	u = acting
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusForbidden, "not_member", "you are not a member of this team")
		return
	}
	if err != nil {
		s.log.Error("organisation membership", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal server error")
		return
	}
	if !allowed(w, r, u) || !reachable(w, r, u) {
		return
	}
	ctx = store.WithOrg(ctx, org)
	if limited(u) {
		ctx = store.WithProjects(ctx, u.ProjectIDs)
	}
	ctx = context.WithValue(ctx, userKey, u)
	if token != nil {
		ctx = context.WithValue(ctx, tokenKey, token)
	}
	r = r.WithContext(ctx)
	if !s.scope(w, r) {
		return
	}
	next(w, r)
}

// actAs gives u their role in org ("" for their first organisation) and answers the
// organisation. A platform admin acts as an owner in any organisation; anyone else must
// be a member (ErrNotFound). In a suspended organisation, members can only look.
func (s *Server) actAs(ctx context.Context, u store.User, org string) (store.User, string, error) {
	if org == "" {
		orgs, err := s.store.UserOrganizations(ctx, u.ID)
		if err != nil {
			return u, "", err
		}
		if len(orgs) == 0 && !u.PlatformAdmin {
			return u, "", store.ErrNotFound
		}
		org = store.DefaultOrgID
		if len(orgs) > 0 {
			org = orgs[0].ID
		}
	}
	o, err := s.store.GetOrganization(ctx, org)
	if err != nil {
		return u, "", err
	}
	member, err := s.store.Membership(ctx, org, u)
	switch {
	case errors.Is(err, store.ErrNotFound) && u.PlatformAdmin:
		u.Role, u.OriginalOwner, u.AllProjects, u.ProjectIDs = account.RoleOwner, false, true, nil
	case err != nil:
		return u, "", err
	default:
		u = member
	}
	if o.Status == store.OrgSuspended && !u.PlatformAdmin {
		u.Suspended = true
	}
	return u, org, nil
}

func (s *Server) tokenAuth(w http.ResponseWriter, r *http.Request, header string, next http.HandlerFunc) {
	ctx := r.Context()
	scheme, raw, ok := strings.Cut(header, " ")
	raw = strings.TrimSpace(raw)
	if !ok || !strings.EqualFold(scheme, "Bearer") || raw == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized", "the Authorization header must be \"Bearer <token>\"")
		return
	}
	t, u, err := s.store.APITokenUser(r.Context(), auth.HashToken(raw))
	if err != nil {
		if err != store.ErrNotFound {
			s.log.Error("api token lookup", "error", err)
		}
		writeError(w, http.StatusUnauthorized, "unauthorized", "invalid or revoked API token")
		return
	}
	if err := s.store.TouchAPIToken(ctx, t.ID); err != nil {
		s.log.Error("api token touch", "error", err)
	}
	s.enter(w, r, u, &t, next)
}

// ownDeletes are the DELETE endpoints a maintainer keeps: their own sessions, login
// methods, API tokens and connected applications, and the reset of the build limits
// (which deletes nothing).
// Turning an app's deploy hook off is a switch, not a deletion, and so is taking a project
// off one's favorites: both stay open too.
var ownDeletes = []string{"/api/auth/", "/api/tokens/", "/api/oauth/grants/", "/api/settings/builds"}

// allowed applies the one rule that covers a whole class of endpoints: a maintainer
// cannot delete. (What a viewer may do, and a member limited to some projects, is in
// access.go.) It is checked for every authenticated request, so a DELETE endpoint
// added later is closed to maintainers without anyone remembering to say so.
func allowed(w http.ResponseWriter, r *http.Request, u store.User) bool {
	if u.Suspended && r.Method != http.MethodGet && r.Method != http.MethodHead && !strings.HasPrefix(r.URL.Path, "/api/auth/") {
		writeError(w, http.StatusForbidden, "org_suspended", "this team is suspended: it can only be viewed")
		return false
	}
	if u.Role == account.RoleOwner || u.Role == account.RoleAdmin || r.Method != http.MethodDelete {
		return true
	}
	if strings.HasSuffix(r.URL.Path, "/deploy-hook") || strings.HasSuffix(r.URL.Path, "/favorite") {
		return true
	}
	for _, p := range ownDeletes {
		if strings.HasPrefix(r.URL.Path, p) {
			return true
		}
	}
	writeError(w, http.StatusForbidden, "forbidden", "your role cannot delete this; ask an admin")
	return false
}

// ownerOnly is for managing users and their roles.
func ownerOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if userFrom(r.Context()).Role != account.RoleOwner {
			writeError(w, http.StatusForbidden, "forbidden", "only an owner can manage users")
			return
		}
		next(w, r)
	}
}

// serverOwnerOnly is for what serves every team on the server, like installing or
// turning off the mail server: its owner only, not a team's admins. On a multi-team
// panel the scope check also asks for a platform admin.
func serverOwnerOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if userFrom(r.Context()).Role != account.RoleOwner {
			writeError(w, http.StatusForbidden, "forbidden", "only the server's owner can do this")
			return
		}
		next(w, r)
	}
}

// adminOnly keeps maintainers away from what would let them step around their role:
// the host shell, the panel's own backups and how people sign in.
func adminOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if role := userFrom(r.Context()).Role; role != account.RoleOwner && role != account.RoleAdmin {
			writeError(w, http.StatusForbidden, "forbidden", "your role cannot do this; ask an admin")
			return
		}
		next(w, r)
	}
}

// sessionOnly refuses API tokens: managing tokens needs the browser session, so a leaked
// token cannot mint more of itself or hide its tracks by revoking others.
func sessionOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if tokenFrom(r.Context()) != nil {
			writeError(w, http.StatusForbidden, "session_required", "this endpoint needs a signed-in browser session, not an API token")
			return
		}
		next(w, r)
	}
}

// SetMultiTenant marks the panel as shared by organisations that must not reach the
// server itself: what scope.go calls the platform's becomes platform admins' only.
func (s *Server) SetMultiTenant(on bool) { s.multiTenant = on }

// proxyTokenHeader carries the secret the proxy adds to every request it passes on.
const proxyTokenHeader = proxy.PanelTokenHeader

// SetProxyToken sets the secret the proxy sends with every request (proxy.Config.PanelToken).
// Without one, X-Forwarded-For is never believed.
func (s *Server) SetProxyToken(token string) { s.proxyToken = token }

func (s *Server) clientIP(r *http.Request) string { return clientIP(r, s.proxyToken) }

// clientIP is the address of the browser. Behind the proxy every request arrives from
// Caddy, which sets X-Forwarded-For to the real client and discards whatever the client
// sent. The header is believed only when the request carries the proxy's token: app
// containers share the proxy's network and reach the panel port directly, so a private
// peer address alone proves nothing, and they would otherwise pick their own address
// (and with it a fresh rate limit for every request).
func clientIP(r *http.Request, proxyToken string) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil || !(peer.IsPrivate() || peer.IsLoopback()) {
		return host
	}
	if proxyToken == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get(proxyTokenHeader)), []byte(proxyToken)) != 1 {
		return host
	}
	xff := r.Header.Get("X-Forwarded-For")
	if i := strings.LastIndexByte(xff, ','); i >= 0 {
		xff = xff[i+1:]
	}
	if fwd, err := netip.ParseAddr(strings.TrimSpace(xff)); err == nil {
		return fwd.String()
	}
	return host
}

// rateLimiter is a fixed-window counter per key, held in memory.
type rateLimiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   map[string]*bucket
}

type bucket struct {
	count int
	reset time.Time
}

func newRateLimiter(max int, window time.Duration) *rateLimiter {
	return &rateLimiter{max: max, window: window, hits: map[string]*bucket{}}
}

// allow records one attempt and reports whether it is within the limit.
func (l *rateLimiter) allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if len(l.hits) > 10_000 { // bound memory under a flood of distinct keys
		for k, b := range l.hits {
			if now.After(b.reset) {
				delete(l.hits, k)
			}
		}
	}
	b := l.hits[key]
	if b == nil || now.After(b.reset) {
		b = &bucket{reset: now.Add(l.window)}
		l.hits[key] = b
	}
	b.count++
	return b.count <= l.max, b.reset.Sub(now)
}

func (s *Server) limit(l *rateLimiter, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ok, retry := l.allow(s.clientIP(r))
		if !ok {
			w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
			writeError(w, http.StatusTooManyRequests, "rate_limited", "too many attempts, try again later")
			return
		}
		next(w, r)
	}
}
