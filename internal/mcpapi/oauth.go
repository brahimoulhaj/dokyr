package mcpapi

import (
	"app/internal/brand"
	"app/internal/store"
	"net/http"
	"net/netip"
	"strings"
)

const (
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

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsLoopback()
}

// handleMCPInfo tells the web app where the MCP endpoint is and whether OAuth works there.
func (s *Server) handleMCPInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, ConnectionInfo(s.store, s.authPublicURL, r))
}

// ConnectionInfo uses the same trusted origin check as MCP authentication.
func ConnectionInfo(st *store.Store, publicURL string, r *http.Request) map[string]any {
	s := &Server{store: st, authPublicURL: publicURL}
	issuer, oauth := s.oauthIssuer(r)
	base := issuer
	if !oauth {
		scheme := "http"
		if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
			scheme = "https"
		}
		base = scheme + "://" + r.Host
	}
	return map[string]any{"url": base + mcpPath, "oauth": oauth, "name": brand.Slug}
}
