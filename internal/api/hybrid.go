package api

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"panel/internal/executor"
	"panel/internal/store"
)

type hybridDocker interface {
	SwarmManager
	Hybrid() bool
	CheckMigration(context.Context) (executor.MigrationPlan, error)
	Migrate(context.Context, string, func() error, func(string) error) error
}

func (s *Server) SetMigration(d hybridDocker, dir string) { s.hybrid = d; s.migrationDir = dir }

func (s *Server) mode() string {
	if s.swarm != nil {
		return "swarm"
	}
	if s.hybrid != nil && s.hybrid.Hybrid() {
		return "hybrid"
	}
	return "standalone"
}

func (s *Server) manager() SwarmManager {
	if s.mode() == "hybrid" {
		return s.hybrid
	}
	return s.swarm
}

func (s *Server) handleMigration(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.hybrid == nil || s.mode() != "standalone" || !s.migrating.TryLock() {
		writeError(w, 409, "migration_unavailable", "Migration unavailable or already in progress")
		return
	}
	defer s.migrating.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	active, err := s.store.ListUnfinishedDeployments(ctx)
	if err != nil || len(active) > 0 {
		writeError(w, 409, "deployments_active", "Wait for pending deployments to finish")
		return
	}
	if r.Method == http.MethodGet {
		p, err := s.hybrid.CheckMigration(ctx)
		if err != nil {
			writeError(w, 409, "preflight_failed", err.Error())
			return
		}
		writeJSON(w, 200, p)
		return
	}
	var in struct {
		Address string `json:"address"`
		Backups bool   `json:"backups"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !in.Backups || in.Address == "" {
		invalid(w, "Confirm backups and supply the private manager IP")
		return
	}
	var snapshot string
	err = s.hybrid.Migrate(ctx, in.Address, func() error {
		dir, err := os.MkdirTemp(s.migrationDir, "before-swarm-")
		if err != nil {
			return err
		}
		snapshot = filepath.Join(dir, "panel.sqlite")
		return s.store.Snapshot(ctx, snapshot)
	}, func(id string) error {
		marker := filepath.Join(s.migrationDir, "swarm-overlay")
		if err := os.WriteFile(marker+".tmp", []byte(id), 0600); err != nil {
			return err
		}
		return os.Rename(marker+".tmp", marker)
	})
	if err != nil {
		s.audit(r, "swarm.failed", "server", "", "", snapshot)
		writeError(w, 409, "migration_failed", err.Error())
		return
	}
	s.audit(r, "swarm.enabled", "server", "", "", snapshot)
	writeJSON(w, 200, map[string]string{"snapshot": snapshot})
}

func (s *Server) handleRuntime(w http.ResponseWriter, r *http.Request) {
	if s.mode() != "hybrid" {
		writeError(w, 409, "hybrid_required", "Enable hybrid mode first")
		return
	}
	var in struct {
		Runtime string `json:"runtime"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	a, err := s.store.GetApp(ctx, r.PathValue("id"))
	if s.storeError(w, "get app", err, "") {
		return
	}
	if in.Runtime != "standalone" && (in.Runtime != "swarm" || !a.SwarmEligible()) {
		invalid(w, "Choose a supported runtime for this app")
		return
	}
	if err := s.store.SetSetting(ctx, store.RuntimeKey(a.ID), in.Runtime); err != nil {
		s.internal(w, "save runtime", err)
		return
	}
	s.audit(r, "app.runtime", "app", a.ID, a.Name, in.Runtime)
	w.WriteHeader(204)
}
