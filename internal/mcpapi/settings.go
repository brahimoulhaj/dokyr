package mcpapi

import (
	"app/internal/store"
	"context"
	"net/http"
	"time"
)

// ProxyApplier pushes the routing state in the database to the running proxy.
type ProxyApplier interface {
	Apply(ctx context.Context) error
}

// SetProxy connects the proxy; without one, settings are saved and applied on its next start.
func (s *Server) SetProxy(p ProxyApplier) { s.proxy = p }

type panelSettings struct {
	Domain    string `json:"domain"`
	ACMEEmail string `json:"acme_email"`
	TLSMode   string `json:"tls_mode"` // "auto" (default) or "http_only"
	// IPAccess: the panel also answers on http://<server-ip>. Turning it off needs a domain.
	IPAccess *bool `json:"ip_access,omitempty"`
}

func (s *Server) handleGetPanelSettings(w http.ResponseWriter, r *http.Request) {
	domain, _, err := s.store.GetSetting(r.Context(), store.SettingPanelDomain)
	if err != nil {
		s.internal(w, "panel settings", err)
		return
	}
	email, _, err := s.store.GetSetting(r.Context(), store.SettingACMEEmail)
	if err != nil {
		s.internal(w, "panel settings", err)
		return
	}
	mode, _, err := s.store.GetSetting(r.Context(), store.SettingPanelTLS)
	if err != nil {
		s.internal(w, "panel settings", err)
		return
	}
	if mode == "" {
		mode = store.TLSAuto
	}
	ipOff, _, err := s.store.GetSetting(r.Context(), store.SettingPanelIPOff)
	if err != nil {
		s.internal(w, "panel settings", err)
		return
	}
	ip := !(ipOff == "true" && domain != "")
	writeJSON(w, http.StatusOK, panelSettings{Domain: domain, ACMEEmail: email, TLSMode: mode, IPAccess: &ip})
}

// handlePanelDNS is the DNS hint for the panel's own domain (see handleDomainDNS).
func (s *Server) handlePanelDNS(w http.ResponseWriter, r *http.Request) {
	domain, _, err := s.store.GetSetting(r.Context(), store.SettingPanelDomain)
	if err != nil {
		s.internal(w, "panel settings", err)
		return
	}
	if domain == "" {
		writeError(w, http.StatusNotFound, "not_found", "no panel domain is set")
		return
	}
	mode, _, err := s.store.GetSetting(r.Context(), store.SettingPanelTLS)
	if err != nil {
		s.internal(w, "panel settings", err)
		return
	}
	writeJSON(w, http.StatusOK, s.dnsHint(r.Context(), domain, mode == store.TLSHTTPOnly))
}

// handleGetOnboarding tells the UI whether to show the onboarding steps.
func (s *Server) handleGetOnboarding(w http.ResponseWriter, r *http.Request) {
	_, done, err := s.store.GetSetting(r.Context(), store.SettingOnboarded)
	if err != nil {
		s.internal(w, "onboarding", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"completed": done})
}

// handleCompleteOnboarding records that the owner finished or skipped onboarding. The
// steps stay reachable afterwards; they are just no longer shown on their own.
func (s *Server) handleCompleteOnboarding(w http.ResponseWriter, r *http.Request) {
	if _, done, err := s.store.GetSetting(r.Context(), store.SettingOnboarded); err != nil {
		s.internal(w, "onboarding", err)
		return
	} else if done {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err := s.store.SetSetting(r.Context(), store.SettingOnboarded, time.Now().UTC().Format(time.RFC3339)); err != nil {
		s.internal(w, "onboarding", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
