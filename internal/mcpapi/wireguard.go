package mcpapi

import (
	"net/http"
	"os"
	"path/filepath"

	"app/internal/wireguard"
)

func (s *Server) SetWireGuard(run wireguard.Runner) { s.wgRun = run }

func (s *Server) wgKey() string {
	if s.migrationDir == "" {
		return ""
	}
	b, _ := os.ReadFile(filepath.Join(s.migrationDir, "wireguard.pub"))
	if !wireguard.ValidKey(string(b)) {
		return ""
	}
	return string(b)
}

func (s *Server) handleWireGuard(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	hub := s.wgKey()
	if hub == "" || s.mode() != "hybrid" || s.wgRun == nil || !s.migrating.TryLock() {
		writeError(w, 409, "wireguard_unavailable", "WireGuard manager unavailable")
		return
	}
	defer s.migrating.Unlock()
	var in struct {
		Key      string `json:"public_key"`
		Endpoint string `json:"endpoint"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !wireguard.ValidKey(in.Key) || in.Key == hub || !wireguard.Endpoint(in.Endpoint) {
		invalid(w, "Enter a worker public key and reachable manager IPv4 address")
		return
	}
	addr, command, err := s.wgRun.Add(r.Context(), hub, in.Key, in.Endpoint)
	if err != nil {
		writeError(w, 409, "wireguard_failed", err.Error())
		return
	}
	s.audit(r, "wireguard.peer", "server", "", addr, "")
	writeJSON(w, 200, map[string]string{"address": addr, "command": command})
}
