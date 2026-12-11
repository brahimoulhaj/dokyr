package oauthauth

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/internal/auth"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/support/authflow"
	"app/teams"
)

const (
	codeTTL       = 5 * time.Minute
	codesMax      = 1000
	scopeMCPRead  = "mcp:read"
	scopeMCPWrite = "mcp:write"
	mcpPath       = "/mcp"
)

var challengeRe = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// Code is an approved OAuth authorization code waiting for exchange.
type Code struct {
	ClientID    string
	RedirectURI string
	UserID      string
	OrgID       string
	Challenge   string
	Scope       string
	Resource    string
	Expires     time.Time
}

var (
	codesMu sync.Mutex
	codes   = map[string]Code{}
)

func addCode(now time.Time, hash string, code Code) bool {
	codesMu.Lock()
	defer codesMu.Unlock()
	for k, v := range codes {
		if now.After(v.Expires) {
			delete(codes, k)
		}
	}
	if len(codes) >= codesMax {
		return false
	}
	codes[hash] = code

	return true
}

// TakeCode removes and returns a pending OAuth code; each code works at most once.
func TakeCode(now time.Time, raw string) (Code, bool) {
	hash := auth.HashToken(raw)
	codesMu.Lock()
	defer codesMu.Unlock()
	code, ok := codes[hash]
	delete(codes, hash)

	return code, ok && now.Before(code.Expires)
}

type Request struct {
	ResponseType        string `json:"response_type"`
	ClientID            string `json:"client_id"`
	RedirectURI         string `json:"redirect_uri"`
	State               string `json:"state"`
	Scope               string `json:"scope"`
	CodeChallenge       string `json:"code_challenge"`
	CodeChallengeMethod string `json:"code_challenge_method"`
	Resource            string `json:"resource"`
}

type AnswerInput struct {
	Request
	Approve  bool `json:"approve"`
	ReadOnly bool `json:"read_only"`
}

type checked struct {
	client   store.OAuthClient
	scope    string
	resource string
	issuer   string
}

type problem struct {
	reason   string
	message  string
	redirect bool
	code     string
}

func Show(r *web.Request) *web.Response {
	q, err := r.Query[Request]()
	if err != nil {
		return web.Fail(err)
	}
	if q.ClientID == "" || q.RedirectURI == "" {
		return inertia.Render("auth/OAuthAuthorize", inertia.Props{
			"problem": "invalid",
			"request": q,
			"client":  nil,
		})
	}

	c, p := checkAuthorize(r, q)
	if p != nil {
		if p.redirect {
			return web.Redirect(errorRedirect(q.RedirectURI, q.State, p.code, p.message, c.issuer)).
				WithStatus(http.StatusSeeOther)
		}

		return inertia.Render("auth/OAuthAuthorize", inertia.Props{
			"problem": p.reason,
			"request": q,
			"client":  nil,
		})
	}

	target, _ := url.Parse(q.RedirectURI)
	team := teams.FromContext(r)

	return inertia.Render("auth/OAuthAuthorize", inertia.Props{
		"problem": "",
		"request": q,
		"client": inertia.Props{
			"client_name":   c.client.Name,
			"client_id":     c.client.ID,
			"verified":      c.client.MetadataURL,
			"redirect_host": target.Scheme + "://" + target.Host,
			"scope":         c.scope,
			"role":          string(team.Role),
		},
	})
}

func Store(r *web.Request) *web.Response {
	in, err := r.Bind[AnswerInput]()
	if err != nil {
		return web.Fail(err)
	}

	c, p := checkAuthorize(r, in.Request)
	switch {
	case p != nil && !p.redirect:
		return web.JSON(map[string]string{
			"message": "this authorization request is not valid",
		}).WithStatus(http.StatusUnprocessableEntity)
	case p != nil:
		return web.JSON(map[string]string{
			"redirect": errorRedirect(in.RedirectURI, in.State, p.code, p.message, c.issuer),
		})
	case !in.Approve:
		return web.JSON(map[string]string{
			"redirect": errorRedirect(in.RedirectURI, in.State, "access_denied", "the user denied access", c.issuer),
		})
	}

	scope := c.scope
	if in.ReadOnly {
		scope = store.OAuthScopeRead
	}

	user := models.CurrentUser(r)
	team := teams.FromContext(r)
	now := date.Now(r)
	code := auth.NewToken()
	pending := Code{
		ClientID:    c.client.ID,
		RedirectURI: in.RedirectURI,
		UserID:      user.ID,
		OrgID:       team.ID,
		Challenge:   in.CodeChallenge,
		Scope:       scope,
		Resource:    c.resource,
		Expires:     now.Add(codeTTL),
	}
	if !addCode(now, auth.HashToken(code), pending) {
		return web.JSON(map[string]string{
			"message": "too many attempts, try again later",
		}).WithStatus(http.StatusTooManyRequests)
	}

	if err := services.Store(r).AddEvent(r, store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     "oauth.authorize",
		TargetType: "oauth_client",
		TargetID:   c.client.ID,
		TargetName: c.client.Name,
		Detail:     scopeString(scope),
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "oauth.authorize", "error", err)
	}

	return web.JSON(map[string]string{
		"redirect": withQuery(in.RedirectURI, url.Values{"code": {code}}, in.State, c.issuer),
	})
}

func checkAuthorize(r *web.Request, in Request) (checked, *problem) {
	issuer, err := authflow.Origin(r)
	if err != nil {
		return checked{}, &problem{reason: "needs_https"}
	}

	client, err := services.Store(r).GetOAuthClient(r, in.ClientID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return checked{issuer: issuer}, &problem{reason: "unknown_client"}
		}
		slog.ErrorContext(r, "oauth client", "error", err)

		return checked{issuer: issuer}, &problem{reason: "internal"}
	}

	if !slices.ContainsFunc(client.RedirectURIs, func(u string) bool { return redirectMatches(u, in.RedirectURI) }) {
		return checked{issuer: issuer}, &problem{reason: "redirect_mismatch"}
	}

	// From here on the redirect URI is the client's own: errors go back to it.
	back := func(code, msg string) (checked, *problem) {
		return checked{issuer: issuer}, &problem{message: msg, redirect: true, code: code}
	}
	if in.ResponseType != "code" {
		return back("unsupported_response_type", "only the authorization code flow is supported")
	}
	if in.CodeChallengeMethod != "S256" || !challengeRe.MatchString(in.CodeChallenge) {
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

	return checked{client: client, scope: scope, resource: resource, issuer: issuer}, nil
}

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

func isLoopbackHost(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

func errorRedirect(redirectURI, state, code, description, issuer string) string {
	return withQuery(redirectURI, url.Values{"error": {code}, "error_description": {description}}, state, issuer)
}

func withQuery(redirectURI string, q url.Values, state, issuer string) string {
	if state != "" {
		q.Set("state", state)
	}
	if issuer != "" {
		q.Set("iss", issuer)
	}
	u, _ := url.Parse(redirectURI)
	existing := u.Query()
	for k, v := range q {
		existing[k] = v
	}
	u.RawQuery = existing.Encode()

	return u.String()
}
