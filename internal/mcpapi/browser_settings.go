package mcpapi

import (
	"net/http"
	"net/mail"
	"strconv"
	"strings"

	"app/internal/proxy"
	"app/internal/store"
)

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
			writeError(w, http.StatusUnprocessableEntity, "invalid", "domain must be a hostname like panel.example.com")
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
			writeError(w, http.StatusConflict, "conflict", "this hostname is already used by an app")
			return
		}
		if in.Domain == s.registryDomain(r.Context()) {
			writeError(w, http.StatusConflict, "conflict", "this hostname is the built-in registry's domain")
			return
		}
		if mailHost, err := s.store.MailHost(r.Context()); err != nil {
			s.internal(w, "panel settings", err)
			return
		} else if mailHost != "" && in.Domain == mailHost {
			writeError(w, http.StatusConflict, "conflict", "this hostname is the mail server's domain")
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
