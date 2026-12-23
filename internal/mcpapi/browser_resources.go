package mcpapi

import (
	"net/http"
	"strings"

	"app/internal/account"
	"app/internal/store"
)

// serverOwnerOnly is for what serves every team on the server: its owner only, not a
// team's admins.
func serverOwnerOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if userFrom(r.Context()).Role != account.RoleOwner {
			writeError(w, http.StatusForbidden, "forbidden", "only the server's owner can do this")
			return
		}
		next(w, r)
	}
}

// resourceActions are the endpoints the agents, workers, network and import screens use.
func (s *Server) resourceActions() map[string]http.HandlerFunc {
	server := func(next http.HandlerFunc) http.HandlerFunc { return platformOnly(serverOwnerOnly(next)) }
	return map[string]http.HandlerFunc{
		"GET /api/agent-engines":                  s.handleAgentEngines,
		"GET /api/agent-operations":               s.handleAgentOperations,
		"GET /api/agents":                         s.handleListAgents,
		"POST /api/agents":                        s.handleCreateAgent,
		"GET /api/agents/{id}":                    s.handleGetAgent,
		"PATCH /api/agents/{id}":                  s.handleUpdateAgent,
		"DELETE /api/agents/{id}":                 s.handleDeleteAgent,
		"GET /api/agents/{id}/logs":               s.handleAgentLogs,
		"GET /api/agents/{id}/metrics":            s.handleResourceMetrics("agent"),
		"GET /api/agents/{id}/usage":              s.handleAgentUsage,
		"POST /api/agents/{id}/{action}":          s.handleAgentAction,
		"GET /api/vpcs":                           s.handleVPCs,
		"PUT /api/apps/{id}/vpc":                  s.handleAppVPC,
		"PUT /api/databases/{id}/placement":       s.handleDBPlacement,
		"GET /api/projects/{id}/network":          server(s.handleProjectNetwork),
		"POST /api/projects/{id}/network":         server(s.handleProjectNetwork),
		"POST /api/projects/{id}/import/dokploy":  s.handleImportDokploy,
		"GET /api/docker/metrics":                 s.handleDockerMetrics,
		"GET /api/docker/migration":               server(s.handleMigration),
		"POST /api/docker/migration":              server(s.handleMigration),
		"PUT /api/docker/runtime/{id}":            server(s.handleRuntime),
		"GET /api/docker/nodes":                   server(s.handleNodes),
		"PUT /api/docker/nodes/{id}/availability": server(s.handleNodeAvailability),
		"POST /api/docker/wireguard/peers":        server(s.handleWireGuard),
	}
}

// Mode is how workloads run on this server: standalone, hybrid or swarm.
func (s *Server) Mode() string { return s.mode() }

// Place saves where a new app runs. It answers why the user may not choose target,
// "" when it is saved.
func (s *Server) Place(r *http.Request, user store.User, a store.App, target string) string {
	return s.problem(r, user, func(w http.ResponseWriter, r *http.Request) bool {
		return s.initialPlacement(w, r, a, target)
	})
}

// DatabaseTargetProblem answers why the user may not put a database on this worker,
// "" when they may.
func (s *Server) DatabaseTargetProblem(r *http.Request, user store.User, worker string) string {
	return s.problem(r, user, func(w http.ResponseWriter, r *http.Request) bool {
		return s.validDatabaseTarget(w, r, worker)
	})
}

func (s *Server) problem(r *http.Request, user store.User, check func(http.ResponseWriter, *http.Request) bool) string {
	p := &problemWriter{header: http.Header{}, body: strings.Builder{}}
	if check(p, r.WithContext(withUser(r.Context(), user))) {
		return ""
	}
	return p.message("this worker cannot be used")
}
