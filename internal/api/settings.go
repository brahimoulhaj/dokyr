package api

import (
	"context"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"panel/internal/proxy"
	"panel/internal/store"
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

// handlePutPanelSettings sets the panel's own domain (served over HTTPS with an automatic
// certificate) and the certificate account email. An empty domain removes it; the panel
// stays reachable on http://<server-ip> either way.
func (s *Server) handlePutPanelSettings(w http.ResponseWriter, r *http.Request) {
	var in panelSettings
	if !readJSON(w, r, &in) {
		return
	}
	in.Domain = strings.ToLower(strings.TrimSpace(in.Domain))
	in.ACMEEmail = strings.TrimSpace(in.ACMEEmail)
	if in.TLSMode == "" {
		in.TLSMode = store.TLSAuto
	}
	if !store.ValidTLSMode(in.TLSMode) {
		writeError(w, http.StatusUnprocessableEntity, "invalid", `tls_mode must be "auto" or "http_only"`)
		return
	}
	ipAccess := in.IPAccess == nil || *in.IPAccess
	if !ipAccess && in.Domain == "" {
		writeError(w, http.StatusUnprocessableEntity, "invalid", "IP access can only be turned off once the panel has a domain")
		return
	}
	in.IPAccess = &ipAccess
	if in.Domain != "" {
		if err := proxy.ValidHost(in.Domain); err != nil {
			writeError(w, http.StatusUnprocessableEntity, "invalid", "the domain must be a name like panel.example.com")
			return
		}
	}
	if in.ACMEEmail != "" {
		if a, err := mail.ParseAddress(in.ACMEEmail); err != nil || a.Address != in.ACMEEmail {
			writeError(w, http.StatusUnprocessableEntity, "invalid", "acme_email must be an email address")
			return
		}
	}
	if in.Domain != "" {
		taken, err := s.store.HostRouted(r.Context(), in.Domain)
		if err != nil {
			s.internal(w, "panel settings", err)
			return
		}
		if taken {
			writeError(w, http.StatusConflict, "conflict", "this domain is already used by an app")
			return
		}
		if in.Domain == s.registryDomain(r.Context()) {
			writeError(w, http.StatusConflict, "conflict", "the built-in registry uses this domain")
			return
		}
		if mailHost, err := s.mailHost(r.Context()); err != nil {
			s.internal(w, "panel settings", err)
			return
		} else if mailHost != "" && in.Domain == mailHost {
			writeError(w, http.StatusConflict, "conflict", "the mail server uses this domain")
			return
		}
	}
	old, _, err := s.store.GetSetting(r.Context(), store.SettingPanelDomain)
	if err != nil {
		s.internal(w, "panel settings", err)
		return
	}
	if old != in.Domain {
		if err := s.retirePanelDomain(r.Context(), old, in.Domain); err != nil {
			s.internal(w, "panel settings", err)
			return
		}
	}
	for key, value := range map[string]string{store.SettingPanelDomain: in.Domain, store.SettingACMEEmail: in.ACMEEmail, store.SettingPanelTLS: in.TLSMode, store.SettingPanelIPOff: strconv.FormatBool(!ipAccess)} {
		if err := s.store.SetSetting(r.Context(), key, value); err != nil {
			s.internal(w, "panel settings", err)
			return
		}
	}
	s.audit(r, "settings.panel", "settings", "panel", in.Domain, "")
	if !s.applyProxy(r.Context()) {
		writeError(w, http.StatusServiceUnavailable, "proxy_unavailable",
			"saved, but the proxy could not be updated; it is applied when the proxy is back")
		return
	}
	writeJSON(w, http.StatusOK, in)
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

// handleGetOnboarding tells the UI whether to show the first-run screen, and whether the
// Overview shows the checklist of what is left to set up.
func (s *Server) handleGetOnboarding(w http.ResponseWriter, r *http.Request) {
	_, done, err := s.store.GetSetting(r.Context(), store.SettingOnboarded)
	if err != nil {
		s.internal(w, "onboarding", err)
		return
	}
	list, _, err := s.store.GetSetting(r.Context(), store.SettingSetupList)
	if err != nil {
		s.internal(w, "onboarding", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"completed": done, "checklist": list == "true"})
}

// handlePutChecklist shows or hides the checklist on the Overview, for every admin.
func (s *Server) handlePutChecklist(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Shown bool `json:"shown"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if err := s.store.SetSetting(r.Context(), store.SettingSetupList, strconv.FormatBool(in.Shown)); err != nil {
		s.internal(w, "onboarding", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleCompleteOnboarding records that the owner finished or skipped the first-run screen.
// What it did not ask becomes the Overview's checklist.
func (s *Server) handleCompleteOnboarding(w http.ResponseWriter, r *http.Request) {
	if _, done, err := s.store.GetSetting(r.Context(), store.SettingOnboarded); err != nil {
		s.internal(w, "onboarding", err)
		return
	} else if done {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err := s.store.SetSetting(r.Context(), store.SettingSetupList, "true"); err != nil {
		s.internal(w, "onboarding", err)
		return
	}
	if err := s.store.SetSetting(r.Context(), store.SettingOnboarded, time.Now().UTC().Format(time.RFC3339)); err != nil {
		s.internal(w, "onboarding", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
