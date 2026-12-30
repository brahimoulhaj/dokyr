// Package mcpserver exposes the panel to AI agents over the Model Context Protocol.
//
// Every tool is a call to the panel's own HTTP API, made in-process as the agent's user
// (see Caller). So an agent can do exactly what that user could do with an API token, no
// more: the role checks, the session-only endpoints and the audit log all stay where
// they are, in internal/api, and a permission added there applies here without anyone
// remembering to say so. The tool list only hides what the caller's access would refuse
// anyway, so an agent does not plan with tools it cannot use.
package mcpserver

import (
	"context"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"panel/internal/brand"
)

// Request is one call to the panel's HTTP API. Path starts with /api/.
type Request struct {
	Method string
	Path   string
	Query  url.Values
	Body   any // sent as JSON when not nil
	// Stream reads a Server-Sent Events endpoint for this long, then stops it and
	// answers what it sent meanwhile. Zero for an ordinary request.
	Stream time.Duration
}

// Response is what the API answered.
type Response struct {
	Status      int
	ContentType string
	Body        []byte
}

// Caller performs a request as the caller of the current MCP request: who that is comes
// in the token info the HTTP layer attached when it authenticated the request.
type Caller interface {
	Call(ctx context.Context, caller *auth.TokenInfo, req Request) Response
}

// Access is what the caller may do, as far as the tool list is concerned.
type Access struct {
	// Admin is true for the owner and admins: the roles that may delete.
	Admin bool
	// ReadOnly limits the caller to GET requests (an OAuth grant of the "read" scope).
	ReadOnly bool
}

// Servers hands out one MCP server per kind of access, built on first use. The servers
// are stateless: everything about the caller comes with each request.
type Servers struct {
	version string
	caller  Caller

	mu    sync.Mutex
	built map[Access]*mcp.Server
}

// New returns the servers of a panel at this version, calling its API through caller.
func New(version string, caller Caller) *Servers {
	return &Servers{version: version, caller: caller, built: map[Access]*mcp.Server{}}
}

// For returns the server whose tools fit a.
func (s *Servers) For(a Access) *mcp.Server {
	s.mu.Lock()
	defer s.mu.Unlock()
	if srv, ok := s.built[a]; ok {
		return srv
	}
	srv := mcp.NewServer(&mcp.Implementation{Name: brand.Slug, Title: brand.Name, Version: s.version}, &mcp.ServerOptions{
		Instructions: instructions,
	})
	for _, t := range tools {
		if t.allowed(a) {
			t.register(srv, s.caller, a)
		}
	}
	s.built[a] = srv
	return srv
}

// Handler serves the Streamable HTTP transport. access tells which server answers a
// request; the transport is stateless, so any panel instance can answer any request and
// a restart loses nothing.
func (s *Servers) Handler(access func(*http.Request) Access) http.Handler {
	return mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server { return s.For(access(r)) },
		&mcp.StreamableHTTPOptions{
			Stateless:    true,
			JSONResponse: true,
			// The panel sits behind its own proxy, which reaches it over a private
			// network; the Host check below that is the proxy's and the API's job.
			DisableLocalhostProtection: true,
			MaxRequestBodyBytes:        1 << 20,
		})
}

const instructions = brand.Name + ` is a single-server PaaS panel: projects hold apps (containers built from an image or a Git repository) and databases; routes put domains with HTTPS in front of apps.

Start with list_projects or search to find IDs; most tools take an ID, never a name. Deploying, starting, stopping and creating databases run in the background: the answer comes at once and get_deployment or get_database tells how it went. Settings saved with update_app take effect on the next deploy_app.

You act as the user who connected you, with their role: a maintainer cannot delete anything, a viewer changes nothing, either may see only some of the projects, and some actions (host terminal, cron jobs, users, credentials, backups) need that user's own browser session and are refused here. When a tool answers "forbidden" or "session_required", tell the user instead of trying another way.`
