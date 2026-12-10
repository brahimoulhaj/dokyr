package authflow

import (
	"errors"
	"net/url"
	"strings"

	"go.laravel.com/config"
	"go.laravel.com/web"

	"app/internal/store"
	"app/services"
)

// Origin returns the trusted public origin for passkey and OAuth ceremonies, matching
// internal/api.Server.loginOrigin so an arbitrary Host header can never register a
// WebAuthn RP or redirect OAuth codes to an untrusted domain.
func Origin(r *web.Request) (string, error) {
	var candidates []string
	domain, _, err := services.Store(r).GetSetting(r, store.SettingPanelDomain)
	if err != nil {
		return "", err
	}
	if domain != "" {
		candidates = append(candidates, "https://"+domain)
	}
	if appURL := strings.TrimRight(config.From(r).App.URL, "/"); appURL != "" {
		candidates = append(candidates, appURL)
	}

	for _, candidate := range candidates {
		u, err := url.Parse(candidate)
		if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
			continue
		}
		if u.Scheme != "https" && !(u.Scheme == "http" && isLocalHost(u.Hostname())) {
			continue
		}
		origin := u.Scheme + "://" + u.Host
		if strings.EqualFold(u.Host, r.Host) && (r.Header.Get("Origin") == "" || r.Header.Get("Origin") == origin) {
			return origin, nil
		}
	}

	return "", errors.New("open the HTTPS panel domain configured in Settings > General (localhost is supported for development)")
}

func isLocalHost(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}
