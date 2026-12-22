package api

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"panel/internal/account"
	"panel/internal/executor"
	"panel/internal/store"
	"panel/internal/wireguard"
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

// swarmProblem says why this installation's Swarm cannot be used, "" when it can.
func (s *Server) swarmProblem() string {
	if m, ok := s.manager().(interface{ SwarmError() error }); ok {
		if err := m.SwarmError(); err != nil {
			return err.Error()
		}
	}
	return ""
}

// swarmRepair says what is still disconnected although Swarm works again, "" when nothing
// is or while swarmProblem explains more.
func (s *Server) swarmRepair() string {
	if m, ok := s.manager().(interface{ SwarmRepair() error }); ok && s.swarmProblem() == "" {
		if err := m.SwarmRepair(); err != nil {
			return err.Error()
		}
	}
	return ""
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
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	if moving, err := s.store.NetworkMigrationActive(ctx); err != nil || moving {
		writeError(w, 409, "network_busy", "Finish project network migrations first")
		return
	}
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
		WireGuard bool   `json:"wireguard"`
		Address   string `json:"address"`
		Backups   bool   `json:"backups"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.WireGuard {
		if in.Address != "" || s.wgRun == nil {
			invalid(w, "Select one network mode")
			return
		}
		in.Address = wireguard.Address
	} else if s.wgKey() != "" {
		invalid(w, "Resume with WireGuard")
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
		if err := s.store.Snapshot(ctx, snapshot); err != nil {
			return err
		}
		if in.WireGuard {
			key, err := s.wgRun.Manager(ctx)
			if err != nil {
				return err
			}
			marker := filepath.Join(s.migrationDir, "wireguard.pub")
			if err := os.WriteFile(marker+".tmp", []byte(key), 0600); err != nil {
				return err
			}
			return os.Rename(marker+".tmp", marker)
		}
		return nil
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
	manager := s.manager()
	if manager == nil {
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
	if err := s.store.InOrg(ctx, store.KindApp, r.PathValue("id")); err != nil {
		s.outOfScope(w, err)
		return
	}
	a, err := s.store.GetApp(ctx, r.PathValue("id"))
	if s.storeError(w, "get app", err, "") {
		return
	}
	if !s.validPlacement(w, r, a, in.Runtime) {
		return
	}
	if err := s.store.SetSetting(ctx, store.RuntimeKey(a.ID), in.Runtime); err != nil {
		s.internal(w, "save runtime", err)
		return
	}
	s.audit(r, "app.runtime", "app", a.ID, a.Name, in.Runtime)
	w.WriteHeader(204)
}

func (s *Server) validPlacement(w http.ResponseWriter, r *http.Request, a store.App, target string) bool {
	ctx := r.Context()
	user := userFrom(ctx)
	if tokenFrom(ctx) != nil || !user.PlatformAdmin || user.Role != account.RoleOwner {
		writeError(w, 403, "forbidden", "only the server's owner can do this")
		return false
	}
	manager := s.manager()
	if manager == nil {
		writeError(w, 409, "swarm_disabled", "Swarm is disabled")
		return false
	}
	valid := target == "standalone" && (s.mode() == "hybrid" || len(a.Mounts) > 0) || target == "swarm" && a.SwarmEligible()
	if !valid && a.WorkerEligible() && (a.SwarmEligible() || strings.HasPrefix(target, "worker:")) {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		nodes, err := manager.SwarmNodes(ctx)
		if err != nil {
			writeError(w, 503, "swarm_unavailable", "Cannot read Swarm nodes")
			return false
		}
		_, err = executor.Placement(nodes, target, max(2, s.swarmReplicas))
		valid = err == nil
	}
	if !valid {
		invalid(w, "Choose a supported runtime for this app")
		return false
	}

	if err := s.store.CheckHome(ctx, a, target); err != nil {
		invalid(w, err.Error())
		return false
	}
	if len(a.Mounts) > 0 && strings.HasPrefix(target, "worker:") {
		if !s.checkWorker(w, r, strings.TrimPrefix(target, "worker:")) {
			return false
		}
	}
	return true
}

func (s *Server) checkWorker(w http.ResponseWriter, r *http.Request, id string) bool {
	if id == "" {
		return true
	}
	if s.databases == nil {
		writeError(w, 503, "swarm_unavailable", "Cannot read Swarm nodes")
		return false
	}
	if _, err := s.databases.Workers.Host(r.Context(), id); err != nil {
		writeError(w, 409, "worker_unavailable", err.Error())
		return false
	}
	return true
}

func (s *Server) validDatabaseTarget(w http.ResponseWriter, r *http.Request, id string) bool {
	if id == "" {
		return true
	}
	return s.validPlacement(w, r, store.App{SourceType: store.SourceImage}, "worker:"+id) && s.checkWorker(w, r, id)
}

func (s *Server) initialPlacement(w http.ResponseWriter, r *http.Request, a store.App, target string) bool {
	if target == "" {
		return true
	}
	if !s.validPlacement(w, r, a, target) {
		return false
	}
	if err := s.store.SetSetting(r.Context(), store.RuntimeKey(a.ID), target); err != nil {
		s.internal(w, "set placement", err)
		return false
	}
	return true
}
