package mcpapi

import (
	"cmp"
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/internal/executor"
	"app/internal/store"
)

// Idle minutes of a host shell: the default, and the longest that can be set.
const (
	hostIdleDefault = 30
	hostIdleMax     = 480
)

type hostTerminalSettings struct {
	Enabled     bool   `json:"enabled"`
	User        string `json:"user"`         // empty: root
	IdleMinutes *int   `json:"idle_minutes"` // without input before a shell is closed; 0: never
}

func (s *Server) hostTerminalSettings(ctx context.Context) (hostTerminalSettings, error) {
	off, _, err := s.store.GetSetting(ctx, store.SettingHostTermOff)
	if err != nil {
		return hostTerminalSettings{}, err
	}
	user, _, err := s.store.GetSetting(ctx, store.SettingHostTermUsr)
	if err != nil {
		return hostTerminalSettings{}, err
	}
	idle := hostIdleDefault
	if v, ok, err := s.store.GetSetting(ctx, store.SettingHostTermIdle); err != nil {
		return hostTerminalSettings{}, err
	} else if ok {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= hostIdleMax {
			idle = n
		}
	}
	return hostTerminalSettings{Enabled: off != "true", User: user, IdleMinutes: &idle}, nil
}

func (s *Server) handleGetHostTerminalSettings(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.hostTerminalSettings(r.Context())
	if err != nil {
		s.internal(w, "host terminal settings", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled": cfg.Enabled, "user": cfg.User, "idle_minutes": *cfg.IdleMinutes,
		"available": s.hostAvailable,
	})
}

func (s *Server) handlePutHostTerminalSettings(w http.ResponseWriter, r *http.Request) {
	var in hostTerminalSettings
	if !readJSON(w, r, &in) {
		return
	}
	in.User = strings.TrimSpace(in.User)
	if in.User == "root" {
		in.User = ""
	}
	if !executor.ValidHostUser(in.User) {
		invalid(w, "user must be a user name of this server: lowercase letters, digits, - and _")
		return
	}
	if in.IdleMinutes == nil { // a client from before the setting keeps what is saved
		current, err := s.hostTerminalSettings(r.Context())
		if err != nil {
			s.internal(w, "host terminal settings", err)
			return
		}
		in.IdleMinutes = current.IdleMinutes
	}
	if *in.IdleMinutes < 0 || *in.IdleMinutes > hostIdleMax {
		invalid(w, "idle time must be between 0 (never) and "+strconv.Itoa(hostIdleMax)+" minutes")
		return
	}
	off := "false"
	if !in.Enabled {
		off = "true"
	}
	if err := s.store.SetSetting(r.Context(), store.SettingHostTermOff, off); err != nil {
		s.internal(w, "host terminal settings", err)
		return
	}
	if err := s.store.SetSetting(r.Context(), store.SettingHostTermUsr, in.User); err != nil {
		s.internal(w, "host terminal settings", err)
		return
	}
	if err := s.store.SetSetting(r.Context(), store.SettingHostTermIdle, strconv.Itoa(*in.IdleMinutes)); err != nil {
		s.internal(w, "host terminal settings", err)
		return
	}
	detail := "off"
	if in.Enabled {
		detail = "on, as " + cmp.Or(in.User, "root")
		if *in.IdleMinutes > 0 {
			detail += ", closed after " + strconv.Itoa(*in.IdleMinutes) + " min idle"
		}
	}
	s.audit(r, "settings.host_terminal", "settings", "host_terminal", "", detail)
	s.handleGetHostTerminalSettings(w, r)
}
