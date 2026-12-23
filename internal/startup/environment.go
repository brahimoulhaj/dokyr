// Package startup prepares a production panel before Laravel boots: the settings its
// environment leaves out, and the database migrations.
package startup

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"

	"go.laravel.com/config"

	"app/internal/brand"
	panelconfig "app/internal/config"
)

// Environment gives Laravel the settings that a panel.env does not hold. Servers installed
// before the Laravel panel only have DOKYR_* variables there, and an update starts the new
// image with that same environment. A variable that is already set is left alone.
func Environment(env *config.Env, cfg panelconfig.Config) error {
	defaults := map[string]string{
		"DATABASE_URL":   "sqlite:" + cfg.DBPath(),
		"SESSION_DRIVER": "database",
		"SESSION_TABLE":  "web_sessions",
	}
	if cfg.PublicURL != "" {
		defaults["APP_URL"] = cfg.PublicURL
	}
	if _, set := env.Lookup("APP_KEY"); !set {
		key, err := appKey(filepath.Join(cfg.DataDir, "app.key"))
		if err != nil {
			return fmt.Errorf("application key: %w", err)
		}
		defaults["APP_KEY"] = key
	}
	for name, value := range defaults {
		if _, set := env.Lookup(name); set {
			continue
		}
		if err := os.Setenv(name, value); err != nil {
			return err
		}
	}

	// The image sets SERVER_PORT, so an address chosen in panel.env has to replace it.
	if addr, set := env.Lookup(brand.EnvPrefix() + "ADDR"); set {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return fmt.Errorf("%sADDR: %w", brand.EnvPrefix(), err)
		}
		if host != "" {
			if err := os.Setenv("SERVER_HOST", host); err != nil {
				return err
			}
		}
		return os.Setenv("SERVER_PORT", port)
	}
	return nil
}

// appKey reads the key Laravel encrypts cookies with, creating it on first use. It stays in
// the data directory: a new key at each start would sign everybody out.
func appKey(path string) (string, error) {
	key, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return "", err
		}
		raw := make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			return "", err
		}
		key = []byte(base64.StdEncoding.EncodeToString(raw) + "\n")
		err = os.WriteFile(path, key, 0o600)
	}
	if err != nil {
		return "", err
	}
	return "base64:" + strings.TrimSpace(string(key)), nil
}
