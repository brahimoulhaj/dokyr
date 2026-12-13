package mcpapi

import (
	"app/internal/account"
	"app/internal/i18n"
	"app/internal/store"
	"context"
	"errors"
	"net/http"
	"runtime/debug"
	"strings"
	"time"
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
	toolKey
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
				"ms", time.Since(start).Milliseconds(), "ip", r.RemoteAddr)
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

// orgHeader names the organisation a request signed in with a browser session acts in.
// The web app keeps it in a cookie instead (orgCookie), which also reaches what a page
// opens by URL: event streams, terminals, Adminer, downloads. The header wins. Tokens
// and connected applications act in their own organisation and ignore both.
func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if p := principalFrom(r.Context()); p != nil && p.token != nil {
			// An MCP tool call: authenticated at /mcp, and treated as its token.
			s.enter(w, r, p.user, p.token, next)
			return
		}
		writeError(w, http.StatusUnauthorized, "unauthorized", "sign in to continue")
	}
}

func (s *Server) enter(w http.ResponseWriter, r *http.Request, u store.User, token *store.APIToken, next http.HandlerFunc) {
	ctx := r.Context()
	u, org, err := s.accounts.ActAs(ctx, u, token.OrgID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusForbidden, "not_member", "you are not a member of this team")
		return
	}
	if err != nil {
		s.log.Error("organisation membership", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal server error")
		return
	}
	if !allowed(w, r, u) {
		return
	}
	ctx = context.WithValue(store.WithOrg(ctx, org), userKey, u)
	ctx = context.WithValue(ctx, tokenKey, token)
	r = r.WithContext(ctx)
	if !s.scope(w, r) {
		return
	}
	next(w, r)
}

var ownDeletes = []string{"/api/auth/", "/api/tokens/", "/api/oauth/grants/", "/api/settings/builds"}

// allowed applies the one rule that covers a whole class of endpoints: a maintainer
// cannot delete. It is checked for every authenticated request, so a DELETE endpoint
// added later is closed to maintainers without anyone remembering to say so.
func allowed(w http.ResponseWriter, r *http.Request, u store.User) bool {
	if u.Suspended && r.Method != http.MethodGet && r.Method != http.MethodHead && !strings.HasPrefix(r.URL.Path, "/api/auth/") {
		writeError(w, http.StatusForbidden, "org_suspended", "this team is suspended: it can only be viewed")
		return false
	}
	if u.Role == account.RoleOwner || u.Role == account.RoleAdmin || r.Method != http.MethodDelete {
		return true
	}
	if strings.HasSuffix(r.URL.Path, "/deploy-hook") {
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

// SetMultiTenant marks the panel as shared by organisations that must not reach the
// server itself: what scope.go calls the platform's becomes platform admins' only.
func (s *Server) SetMultiTenant(on bool) { s.multiTenant = on }
