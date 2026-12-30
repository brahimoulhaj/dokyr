package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"panel/internal/account"
	"panel/internal/store"
)

// Two kinds of member reach less than the routes themselves say, and both rules are read
// from the route pattern before any handler runs:
//
//   - a viewer only looks. viewerRoutes lists what they may call; everything else is
//     refused, so an endpoint added later is closed to them until someone decides.
//   - a member limited to some projects (store.WithProjects) reaches what lives in those
//     projects, and of what the team shares only limitedRoutes. The scope check (scope.go)
//     answers 404 for the projects they do not see, and lists hold only what they do.
//
// TestViewerRoutes and TestLimitedRoutes fail on a listed route that is gone, and on a new
// GET route no list mentions.

// ownRoutes are about the caller's own account, for every role: sessions, login methods,
// tokens and connected applications. What an admin sets under the same prefixes has its
// own check (adminOnly).
var ownRoutes = []string{"/api/auth/", "/api/tokens", "/api/cli/", "/api/oauth/", "/api/mcp", "/api/orgs"}

func ownRoute(path string) bool {
	for _, p := range ownRoutes {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

func routeSet(patterns ...string) map[string]bool {
	out := make(map[string]bool, len(patterns))
	for _, p := range patterns {
		out[p] = true
	}
	return out
}

// viewerRoutes are what a viewer may call besides ownRoutes: reading, and their own
// favorites.
var viewerRoutes = routeSet(
	"PUT /api/projects/{id}/favorite",
	"DELETE /api/projects/{id}/favorite",

	"GET /api/projects",
	"GET /api/projects/{id}",
	"GET /api/projects/{id}/apps",
	"GET /api/projects/{id}/databases",
	"GET /api/apps/problems",
	"GET /api/apps/{id}", // without the values of its variables: appFor
	"GET /api/apps/{id}/databases",
	"GET /api/apps/{id}/deployments",
	"GET /api/apps/{id}/health-check",
	"GET /api/apps/{id}/logs/stream",
	"GET /api/apps/{id}/mail",
	"GET /api/apps/{id}/metrics",
	"GET /api/apps/{id}/routes",
	"GET /api/apps/{id}/volume-backups",
	"GET /api/deployments/active",
	"GET /api/deployments/{id}",
	"GET /api/deployments/{id}/log",
	"GET /api/deployments/{id}/log/stream",
	"GET /api/routes",
	"GET /api/redirects",
	"GET /api/hosts/{hostname}/dns",
	"GET /api/databases",
	"GET /api/databases/{id}",
	"GET /api/databases/{id}/backup-policies",
	"GET /api/databases/{id}/backups",
	"GET /api/databases/{id}/catalog",
	"GET /api/databases/{id}/logs",
	"GET /api/databases/{id}/metrics",
	"GET /api/databases/{id}/public",
	"GET /api/databases/{id}/public/certificate",
	"GET /api/database-operations/active",
	"GET /api/database-operations/{id}",
	"GET /api/database-engines",
	"GET /api/database-backups/orphaned",
	"GET /api/backups",
	"GET /api/agents",
	"GET /api/agents/{id}",
	"GET /api/agents/{id}/logs",
	"GET /api/agents/{id}/metrics",
	"GET /api/agents/{id}/usage",
	"GET /api/agent-engines",
	"GET /api/agent-operations",
	"GET /api/templates",
	"GET /api/vpcs",
	"GET /api/search",
	"GET /api/changes",
	"GET /api/events",
	"GET /api/events/search",
	"GET /api/host/metrics",
	"GET /api/metrics/host/history",
	"GET /api/docker/metrics",
	"GET /api/git-sources",
	"GET /api/registries",
	"GET /api/s3-connections",
	"GET /api/notifications/kinds",
	"GET /api/notification-channels",
	"GET /api/alert-rules",
	"GET /api/mail/server",
	"GET /api/mail/domains",
	"GET /api/mail/domains/{id}",
	"GET /api/mail/domains/{id}/accounts",
	"GET /api/mail/domains/{id}/forwards",
	"GET /api/mail/accounts/{id}/app-passwords",
	"GET /api/object-store",
	"GET /api/object-store/buckets",
	"GET /api/object-store/keys",
	"GET /api/registry/settings",
	"GET /api/registry/tokens",
	"GET /api/registry/repositories",
	"GET /api/settings/panel",
	"GET /api/settings/panel/dns",
	"GET /api/settings/builds",
	"GET /api/settings/panel-backup",
	"GET /api/onboarding",
	"GET /api/updates",
)

// hiddenFromViewers are the GET routes closed to viewers on purpose: a shell, a password,
// a secret address, or values that may be secrets.
var hiddenFromViewers = routeSet(
	"GET /api/apps/{id}/terminal",
	"GET /api/agents/{id}/terminal",
	"GET /api/databases/{id}/connection",
	"GET /api/databases/{id}/users/{user}/connection",
	"GET /api/projects/{id}/environment", // plain values
	"GET /api/apps/{id}/deploy-hook",     // the address deploys
	"GET /api/apps/{id}/managed-copy",    // part of a copy they cannot start
	"GET /api/git-sources/{id}/repos",    // lists private repositories, for a form they do not have
	"GET /api/git-sources/{id}/branches",
)

// limitedRoutes are what a member limited to some projects may call besides ownRoutes and
// what names a resource of a project in its path. Lists hold their projects' rows only; the
// other reads are what the forms of an app need, or say nothing about other projects.
var limitedRoutes = routeSet(
	"GET /api/projects",
	"GET /api/search",
	"GET /api/changes", // table names only; without the containers' metrics
	"GET /api/events",
	"GET /api/events/search",
	"GET /api/backups",
	"GET /api/apps/problems",
	"GET /api/deployments/active",
	"GET /api/routes",
	"POST /api/routes",
	"GET /api/redirects",
	"POST /api/redirects", // to a domain of their projects
	"GET /api/databases",
	"POST /api/databases",
	"GET /api/database-operations/active",
	"GET /api/database-engines",
	"GET /api/alert-rules",
	"POST /api/alert-rules", // on an app or a database of their projects
	"GET /api/templates",
	"GET /api/vpcs",
	"GET /api/git-sources",
	"GET /api/git-sources/{id}/repos",
	"GET /api/git-sources/{id}/branches",
	"GET /api/registries",
	"GET /api/s3-connections",
	"GET /api/notifications/kinds",
	"GET /api/notification-channels",
	"GET /api/mail/server",
	"GET /api/mail/domains",
	"GET /api/host/metrics",
	"GET /api/metrics/host/history",
	"GET /api/settings/panel",
	"GET /api/settings/builds",
	"GET /api/onboarding",
	"GET /api/updates",
)

// limitedOut are the GET routes of the whole team or server that are closed to a member
// limited to some projects.
var limitedOut = routeSet(
	"GET /api/agents", "GET /api/agents/{id}", "GET /api/agents/{id}/logs", "GET /api/agents/{id}/metrics",
	"GET /api/agents/{id}/usage", "GET /api/agents/{id}/terminal", "GET /api/agent-engines", "GET /api/agent-operations",
	"GET /api/database-backups/orphaned", // of databases that are gone, whatever their project was
	"GET /api/docker/metrics",            // names every container
	"GET /api/mail/domains/{id}", "GET /api/mail/domains/{id}/accounts", "GET /api/mail/domains/{id}/forwards",
	"GET /api/mail/accounts/{id}/app-passwords",
	"GET /api/object-store", "GET /api/object-store/buckets", "GET /api/object-store/keys",
	"GET /api/registry/settings", "GET /api/registry/tokens", "GET /api/registry/repositories",
	"GET /api/settings/panel/dns", "GET /api/settings/panel-backup",
)

// limited reports whether u sees only some projects of the organisation they act in.
func limited(u store.User) bool { return !u.AllProjects && account.Limitable(u.Role) }

func isViewer(u store.User) bool { return u.Role == account.RoleViewer }

// projectRoute reports whether the route names, first in its path, something that lives in
// a project: the scope check then decides.
func projectRoute(path string) bool {
	names := wildcards(path)
	if len(names) == 0 {
		return false
	}
	rule, ok := ruleFor(path, names[0])
	return ok && store.InProjects(rule.kind)
}

// reachable answers false, having written the response, when the route is not one u may
// call as a viewer or as a member limited to some projects.
func reachable(w http.ResponseWriter, r *http.Request, u store.User) bool {
	path := patternPath(r.Pattern)
	if ownRoute(path) {
		return true
	}
	if isViewer(u) && !viewerRoutes[r.Pattern] {
		writeError(w, http.StatusForbidden, "forbidden", "your role can only view, and not this; ask an admin")
		return false
	}
	if limited(u) && !limitedRoutes[r.Pattern] && !projectRoute(path) {
		writeError(w, http.StatusForbidden, "forbidden", "you have access to some projects only, and this is not part of them; ask an owner")
		return false
	}
	return true
}

// What hostProblem answers.
const (
	hostOfTeam    = "another team uses this domain"
	hostOfProject = "a project you cannot see uses this domain"
)

// hostProblem says why host is not the caller's to route: another team uses it, or a
// project they cannot see. "" when it is theirs or free.
func (s *Server) hostProblem(ctx context.Context, host string) (string, error) {
	org, err := s.store.OrgOf(ctx, store.KindHost, host)
	if errors.Is(err, store.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if org != store.OrgFrom(ctx) {
		return hostOfTeam, nil
	}
	if err := s.store.InOrg(ctx, store.KindHost, host); errors.Is(err, store.ErrNotFound) {
		return hostOfProject, nil
	} else if err != nil {
		return "", err
	}
	return "", nil
}

// mayJoin answers 403 and reports false when the caller, limited to some projects, would
// put a workload on a named network that only other projects are on.
func (s *Server) mayJoin(w http.ResponseWriter, r *http.Request, vpc *string) bool {
	if vpc == nil || *vpc == "" || *vpc == store.ProjectVPC {
		return true
	}
	hidden, err := s.store.VPCHidden(r.Context(), *vpc)
	if err != nil {
		s.internal(w, "network members", err)
		return false
	}
	if hidden {
		writeError(w, http.StatusForbidden, "forbidden", "projects you cannot see use this network; choose another name, or ask an admin")
		return false
	}
	return true
}

// mayMount is the same for the volumes next mounts and prev does not.
func (s *Server) mayMount(w http.ResponseWriter, r *http.Request, prev, next store.AppInput) bool {
	if !store.ProjectLimited(r.Context()) {
		return true
	}
	had := map[string]bool{}
	for _, m := range prev.Mounts {
		had[m.Source] = m.Type == "volume"
	}
	for _, m := range next.Mounts {
		if m.Type != "volume" || had[m.Source] {
			continue
		}
		hidden, err := s.store.VolumeHidden(r.Context(), m.Source)
		if err != nil {
			s.internal(w, "volume users", err)
			return false
		}
		if hidden {
			writeError(w, http.StatusForbidden, "forbidden", "a project you cannot see uses the volume "+m.Source+"; choose another name, or ask an admin")
			return false
		}
	}
	return true
}

// appFor is the app as u may see it. A viewer gets the names of its variables, all marked
// secret, and not what files and variables hold: any of it may be a password.
func appFor(u store.User, a store.App) appJSON {
	out := toAppJSON(a)
	if !isViewer(u) {
		return out
	}
	out.Environment = map[string]string{}
	out.EnvironmentMeta = make(map[string]store.EnvVarMeta, len(a.Environment))
	for key := range a.Environment {
		scope := a.EnvMeta[key].Scope
		if scope == "" {
			scope = store.EnvScopeRuntime
		}
		out.EnvironmentMeta[key] = store.EnvVarMeta{Scope: scope, Secret: true}
	}
	// Comments between the variables are the owner's notes.
	out.EnvironmentOrder = []string{}
	for _, line := range a.EnvOrder {
		if _, ok := a.Environment[line]; ok {
			out.EnvironmentOrder = append(out.EnvironmentOrder, line)
		}
	}
	out.Mounts = append([]store.AppMount{}, a.Mounts...)
	for i := range out.Mounts {
		out.Mounts[i].Content = ""
	}
	return out
}

// agentFor is the agent as u may see it: the callback address holds a token that signs the
// agent in, which a viewer does not get.
func agentFor(u store.User, a agentJSON) agentJSON {
	if isViewer(u) {
		a.OAuthCallbackURL = ""
	}
	return a
}

// nonNil is list, as [] and not null in JSON.
func nonNil(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}
