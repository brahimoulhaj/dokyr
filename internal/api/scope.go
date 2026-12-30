package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"

	"panel/internal/store"
)

// An authenticated request acts in one organisation (see store.WithOrg). Before its
// handler runs, scope checks that every resource it names belongs to that organisation:
//
//   - the IDs in its path, by the rules below, and
//   - the IDs in its JSON body, by their field name (bodyKinds).
//
// For a member limited to some projects, it has to be in one of these too (access.go).
//
// A resource of another organisation answers 404, as one that does not exist: a
// customer cannot learn that another's ID is real. Handlers then look resources up by ID
// as before. The check is on the route pattern, so a new route is covered by the rule of
// its path prefix; a path wildcard no rule names is refused (500) rather than let through,
// and TestEveryRouteIsScoped fails on it.

// scopeRule says what a path wildcard names, for every route whose path starts with prefix.
type scopeRule struct {
	prefix   string // of the route's path, up to and including the wildcard
	wildcard string
	kind     string // a store.Kind*, or one of the kinds below
}

const (
	kindMember   = "member"   // a user, as a member of the organisation
	kindSelf     = "self"     // the caller's own sessions and passkeys: the handler filters by user
	kindChild    = "child"    // inside a resource checked by an earlier rule of the same path
	kindName     = "name"     // not a resource: a template or an action name
	kindPlatform = "platform" // the server's own: platform admins only (multi-tenant panels)
	kindFiltered = "filtered" // shared by teams: the handler shows a team only its own
)

var scopeRules = []scopeRule{
	{"/api/projects/{id}", "id", store.KindProject},
	{"/api/projects/{id}/templates/{template}", "template", kindName},
	{"/api/apps/{id}", "id", store.KindApp},
	{"/api/deployments/{id}", "id", store.KindDeployment},
	{"/api/databases/{id}", "id", store.KindDatabase},
	{"/api/databases/{id}/backups/{backup}", "backup", kindChild},
	{"/api/databases/{id}/databases/{database}", "database", kindChild},
	{"/api/databases/{id}/users/{user}", "user", kindChild},
	{"/api/databases/{id}/{action}", "action", kindName},
	{"/api/agents/{id}", "id", store.KindAgent},
	{"/api/agents/{id}/{action}", "action", kindName},
	{"/api/database-operations/{id}", "id", store.KindDatabaseOperation},
	{"/api/volume-backups/{id}", "id", store.KindVolumeBackup},
	{"/api/routes/{id}", "id", store.KindRoute},
	{"/api/redirects/{id}", "id", store.KindRedirect},
	{"/api/hosts/{hostname}", "hostname", store.KindHost},
	{"/api/registries/{id}", "id", store.KindRegistry},
	{"/api/git-sources/{id}", "id", store.KindGitSource},
	{"/api/s3-connections/{id}", "id", store.KindS3Connection},
	{"/api/notification-channels/{id}", "id", store.KindNotificationChannel},
	{"/api/alert-rules/{id}", "id", store.KindAlertRule},
	{"/api/tokens/{id}", "id", store.KindAPIToken},
	{"/api/oauth/grants/{id}", "id", store.KindOAuthGrant},
	{"/api/invites/{id}", "id", store.KindInvite},
	{"/api/mail/domains/{id}", "id", store.KindMailDomain},
	{"/api/mail/accounts/{id}", "id", store.KindMailAccount},
	{"/api/mail/forwards/{id}", "id", store.KindMailForward},
	{"/api/mail/queue/{id}", "id", kindFiltered},
	{"/api/mail/accounts/{id}/app-passwords/{password}", "password", kindChild},
	{"/api/users/{id}", "id", kindMember},
	{"/api/auth/sessions/{id}", "id", kindSelf},
	{"/api/auth/passkeys/{id}", "id", kindSelf},
	{"/api/hooks/deploy/{token}", "token", kindName}, // a credential, outside requireAuth
	{"/api/hooks/gitlab/{id}", "id", kindName},       // its secret is checked, outside requireAuth
	{"/api/agent-proxy/{id}", "id", kindName},        // per-agent proxy_token, outside requireAuth
	{"/api/agent-proxy/{id}/{path...}", "path", kindName},
	{"/api/agent-oauth/{token}", "token", kindName}, // per-agent oauth_token, outside requireAuth
}

// platformPrefixes are the server's own: its shell, scheduled jobs, updates, backups of
// the panel, sign-in settings, the built-in registry and object storage, host metrics,
// containers no app owns. On a multi-tenant panel only platform admins reach them.
var platformPrefixes = []string{
	"/api/host/", "/api/cron-jobs", "/api/orphans", "/api/updates", "/api/settings/panel-backup",
	"/api/docker/", "/api/metrics/", "/api/database-backups/orphaned", "/api/object-store",
	"/api/mail/server/operation", "/api/registry/", "/api/auth/github/config", "/api/platform/",
}

// platformWrites are readable by everyone (the web app shows them) but changed by platform
// admins only.
var platformWrites = []string{"/api/settings/panel", "/api/settings/builds", "/api/mail/server", "/api/mail/relay"}

// bodyKinds are the JSON fields, anywhere in a request body, that name a resource.
var bodyKinds = map[string][]string{
	"project_id":       {store.KindProject},
	"app_id":           {store.KindApp},
	"app_ids":          {store.KindApp},
	"instance_id":      {store.KindDatabase},
	"registry_id":      {store.KindRegistry},
	"git_source_id":    {store.KindGitSource},
	"s3_connection_id": {store.KindS3Connection},
	"channel_id":       {store.KindNotificationChannel},
	"domain_id":        {store.KindMailDomain},
	"target_id":        {store.KindApp, store.KindDatabase}, // alert rules and restores: an app or a database
}

// hostKeys are the JSON fields that name a hostname to route or redirect. A hostname
// another organisation already uses is refused: it could otherwise take a path of a
// site that is not its own. (Proving a domain is one's own, by DNS, is a later step.)
var hostKeys = []string{"hostname"}

// maxScopedBody bounds how much of a JSON body is read for its IDs. Larger bodies are
// refused here; no endpoint takes one.
const maxScopedBody = 8 << 20

// patternPath is the path of a route pattern such as "GET /api/apps/{id}".
func patternPath(pattern string) string {
	if _, path, ok := strings.Cut(pattern, " "); ok {
		return path
	}
	return pattern
}

// wildcards are the names of a pattern's path wildcards, in order.
func wildcards(path string) []string {
	var out []string
	for _, seg := range strings.Split(path, "/") {
		if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") {
			out = append(out, strings.TrimSuffix(strings.Trim(seg, "{}"), "..."))
		}
	}
	return out
}

// ruleFor is the rule naming this wildcard of the path, if any.
func ruleFor(path, wildcard string) (scopeRule, bool) {
	for _, rule := range scopeRules {
		if rule.wildcard == wildcard && (path == rule.prefix || strings.HasPrefix(path, rule.prefix+"/")) {
			return rule, true
		}
	}
	return scopeRule{}, false
}

func platformPath(path string) bool {
	for _, p := range platformPrefixes {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

func isPlatform(method, path string) bool {
	if platformPath(path) {
		return true
	}
	if method != http.MethodGet && method != http.MethodHead {
		for _, p := range platformWrites {
			if path == p || strings.HasPrefix(path, p+"/") {
				return true
			}
		}
	}
	return false
}

// scope answers false, having written the response, when the request names something
// outside its organisation or needs a platform admin it does not have.
func (s *Server) scope(w http.ResponseWriter, r *http.Request) bool {
	ctx := r.Context()
	path := patternPath(r.Pattern)
	if s.multiTenant && isPlatform(r.Method, path) && !userFrom(ctx).PlatformAdmin {
		writeError(w, http.StatusForbidden, "forbidden", "this is the server's own: only a platform admin can do this")
		return false
	}
	if platformPath(path) {
		return true // the server's own: nothing in it belongs to an organisation
	}
	for _, name := range wildcards(path) {
		rule, ok := ruleFor(path, name)
		if !ok {
			s.log.Error("route without an organisation scope", "pattern", r.Pattern, "wildcard", name)
			writeError(w, http.StatusInternalServerError, "internal", "internal server error")
			return false
		}
		switch rule.kind {
		case kindSelf, kindChild, kindName, kindPlatform, kindFiltered:
			continue
		case kindMember:
			if _, err := s.store.MemberRole(ctx, store.OrgFrom(ctx), r.PathValue(name)); err != nil {
				return s.outOfScope(w, err)
			}
		default:
			if err := s.store.InOrg(ctx, rule.kind, r.PathValue(name)); err != nil {
				return s.outOfScope(w, err)
			}
		}
	}
	return s.scopeBody(w, r)
}

// scopeBody checks the IDs a JSON body names, and puts the body back for the handler.
func (s *Server) scopeBody(w http.ResponseWriter, r *http.Request) bool {
	// Whatever the Content-Type: readJSON decodes the body without looking at it.
	if r.Body == nil || r.Body == http.NoBody || r.Method == http.MethodGet || r.Method == http.MethodHead {
		return true
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxScopedBody+1))
	r.Body.Close()
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "could not read the request body")
		return false
	}
	if len(raw) > maxScopedBody {
		writeError(w, http.StatusRequestEntityTooLarge, "too_large", "request body too large")
		return false
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	var body any
	if json.Unmarshal(raw, &body) != nil {
		return true // not JSON after all: the handler answers that
	}
	// An ID in a body is a field the request got wrong (422), as it always was for one
	// that does not exist: one of another organisation answers the same.
	for _, ref := range bodyRefs(body, nil) {
		err := s.inOrgAny(r, ref.kinds, ref.id)
		if errors.Is(err, store.ErrNotFound) && r.Pattern == connectDatabaseRoute && strings.EqualFold(ref.key, "instance_id") {
			err = s.sharedWithAll(r.Context(), ref.id)
		}
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusUnprocessableEntity, "not_found", ref.key+" names nothing this team has")
			return false
		}
		if err != nil {
			return s.outOfScope(w, err)
		}
	}
	for _, host := range hostRefs(body, nil) {
		problem, err := s.hostProblem(r.Context(), bareHost(host))
		if err != nil {
			return s.outOfScope(w, err)
		}
		switch problem {
		case hostOfTeam:
			writeError(w, http.StatusConflict, "host_taken", "another team uses this domain")
			return false
		case hostOfProject:
			writeError(w, http.StatusConflict, "host_taken", "a project you cannot see uses this domain")
			return false
		}
	}
	return true
}

// bareHost is the hostname of "Shop.example.com", "https://shop.example.com:443/api" or
// "shop.example.com.", as routes store it.
func bareHost(v string) string {
	if _, rest, ok := strings.Cut(v, "://"); ok {
		v = rest
	}
	v, _, _ = strings.Cut(v, "/")
	if h, _, err := net.SplitHostPort(v); err == nil {
		v = h
	}
	return strings.ToLower(strings.TrimSuffix(v, "."))
}

// hostRefs collects the hostnames under a key of hostKeys, at any depth.
func hostRefs(v any, out []string) []string {
	switch v := v.(type) {
	case map[string]any:
		for key, val := range v {
			for _, k := range hostKeys {
				if host, ok := val.(string); ok && host != "" && strings.EqualFold(key, k) {
					out = append(out, host)
				}
			}
			out = hostRefs(val, out)
		}
	case []any:
		for _, item := range v {
			out = hostRefs(item, out)
		}
	}
	return out
}

type bodyRef struct {
	key   string
	kinds []string
	id    string
}

// bodyRefs collects every non-empty ID under a key of bodyKinds, at any depth. Keys
// compare as encoding/json matches them to struct fields: without regard to case.
func bodyRefs(v any, out []bodyRef) []bodyRef {
	switch v := v.(type) {
	case map[string]any:
		for key, val := range v {
			if kinds, ok := bodyKind(key); ok {
				for _, id := range ids(val) {
					out = append(out, bodyRef{key, kinds, id})
				}
				continue
			}
			out = bodyRefs(val, out)
		}
	case []any:
		for _, item := range v {
			out = bodyRefs(item, out)
		}
	}
	return out
}

func bodyKind(key string) ([]string, bool) {
	for name, kinds := range bodyKinds {
		if strings.EqualFold(key, name) {
			return kinds, true
		}
	}
	return nil, false
}

func ids(v any) []string {
	switch v := v.(type) {
	case string:
		if v != "" {
			return []string{v}
		}
	case []any:
		var out []string
		for _, item := range v {
			if s, ok := item.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// connectDatabaseRoute connects an app to a database, which one of another project may be
// when it is accessible from all of them.
const connectDatabaseRoute = "POST /api/apps/{id}/database"

// sharedWithAll is nil when the database is one of the organisation that every project may
// use, also for a member who does not see the project it is in; ErrNotFound otherwise.
func (s *Server) sharedWithAll(ctx context.Context, id string) error {
	if err := s.store.InOrg(store.WithOrg(ctx, store.OrgFrom(ctx)), store.KindDatabase, id); err != nil {
		return err
	}
	d, err := s.store.GetDBInstance(ctx, id)
	if err == nil && !d.Shared {
		err = store.ErrNotFound
	}
	return err
}

func (s *Server) inOrgAny(r *http.Request, kinds []string, id string) error {
	err := store.ErrNotFound
	for _, kind := range kinds {
		if err = s.store.InOrg(r.Context(), kind, id); err == nil || !errors.Is(err, store.ErrNotFound) {
			return err
		}
	}
	return err
}

func (s *Server) outOfScope(w http.ResponseWriter, err error) bool {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "not found")
	} else {
		s.log.Error("organisation scope", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal server error")
	}
	return false
}
