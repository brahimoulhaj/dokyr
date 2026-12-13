package mcpapi

import (
	"app/internal/store"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

func (s *Server) SetAuthPublicURL(publicURL string) {
	s.authPublicURL = strings.TrimRight(publicURL, "/")
}

// Only configured panel origins are trusted; a supplied Host cannot register an RP
// or redirect OAuth codes to an arbitrary domain.
func (s *Server) loginOrigin(r *http.Request) (string, error) {
	var candidates []string
	domain, _, err := s.store.GetSetting(r.Context(), store.SettingPanelDomain)
	if err != nil {
		return "", err
	}
	if domain != "" {
		// HTTP-only describes the connection from a TLS-terminating CDN to Caddy,
		// not the browser's origin. The configured hostname remains trusted for
		// HTTPS authentication; plain HTTP origins are still refused below.
		candidates = append(candidates, "https://"+domain)
	}
	// The updater preserves the data directory and the install-time environment.
	// Prefer the live panel-domain setting so an old HTTP/IP setup URL does not
	// need an environment-file migration when a new image starts.
	candidates = append(candidates, s.authPublicURL)
	for _, candidate := range candidates {
		u, err := url.Parse(candidate)
		if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
			continue
		}
		if u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1")) {
			continue
		}
		origin := u.Scheme + "://" + u.Host
		if strings.EqualFold(u.Host, r.Host) && (r.Header.Get("Origin") == "" || r.Header.Get("Origin") == origin) {
			return origin, nil
		}
	}
	return "", errors.New("open the HTTPS panel domain configured in Settings > General (localhost is supported for development)")
}
