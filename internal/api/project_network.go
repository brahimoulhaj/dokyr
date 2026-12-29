package api

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"panel/internal/executor"
	"panel/internal/store"
)

type projectMigrator interface {
	MigrateProject(context.Context, executor.NetworkScope, bool, string, func(executor.NetworkPlan) error) (executor.NetworkPlan, error)
}

func (s *Server) SetProjectMigrator(m projectMigrator, dir string) {
	s.projectMigrator = m
	s.migrationDir = dir
}

func (s *Server) handleProjectNetwork(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !s.migrating.TryLock() {
		writeError(w, 409, "migration_busy", "Another network migration is in progress")
		return
	}
	defer s.migrating.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	p, err := s.store.GetProject(ctx, r.PathValue("id"))
	if s.storeError(w, "get project", err, "") {
		return
	}
	// Before switch, the flag describes the source. During switch it selects
	// the destination for new deployments, while existing endpoints overlap.
	phase := p.NetworkPhase
	target := !p.PrivateNetwork
	if phase == "switch" {
		target = p.PrivateNetwork
	}
	var scope executor.NetworkScope
	var commit func(executor.NetworkPlan) error
	if r.Method == http.MethodPost {
		var in struct {
			Phase   *string `json:"phase"`
			Private *bool   `json:"private_network"`
			Confirm bool    `json:"confirm"`
			Reverse bool    `json:"reverse"`
		}
		if !readJSON(w, r, &in) {
			return
		}
		if !in.Confirm || in.Private == nil || in.Phase == nil {
			invalid(w, "Confirm the project network change")
			return
		}
		if *in.Phase != phase || *in.Private != target || (in.Reverse && phase == "") {
			writeError(w, 409, "network_changed", "Refresh the migration check")
			return
		}
		if in.Reverse {
			target = !target
			if phase == "prepare" {
				phase = "cancel"
			} else {
				phase = ""
			}
		}
		commit = func(plan executor.NetworkPlan) error {
			current, err := s.networkScope(ctx, p.ID)
			if err != nil {
				return err
			}
			if !maps.Equal(current.Apps, scope.Apps) || !maps.Equal(current.Databases, scope.Databases) {
				return store.ErrConflict
			}
			selected := target
			next := "switch"
			switch {
			case phase == "switch" || plan.Services+plan.Containers == 0:
				next = ""
			case phase == "" && plan.Services > 1:
				next = "prepare"
				selected = p.PrivateNetwork
			}
			return s.store.ChangeProjectNetwork(ctx, p, selected, next)
		}
	}
	scope, err = s.networkScope(ctx, p.ID)
	if err != nil {
		writeError(w, 409, "network_busy", err.Error())
		return
	}
	if commit != nil && p.NetworkPhase == "" && (len(scope.Apps) > 0 || len(scope.Databases) > 0) {
		dir, err := os.MkdirTemp(s.migrationDir, "before-project-network-")
		if err != nil || s.store.Snapshot(ctx, filepath.Join(dir, "panel.sqlite")) != nil {
			writeError(w, 500, "snapshot_failed", "Could not snapshot panel data")
			return
		}
	}
	plan := executor.NetworkPlan{Redeploy: []string{}}
	if len(scope.Apps)+len(scope.Databases) > 0 {
		if s.projectMigrator == nil {
			writeError(w, 503, "docker_unavailable", "Docker is unavailable")
			return
		}
		plan, err = s.projectMigrator.MigrateProject(ctx, scope, target, phase, commit)
	} else if commit != nil {
		err = commit(plan)
	}
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			err = errors.New("Project changed during migration. Check again")
		}
		writeError(w, 409, "network_migration_failed", err.Error())
		return
	}
	if commit == nil {
		writeJSON(w, 200, struct {
			executor.NetworkPlan
			Phase   string `json:"phase"`
			Private bool   `json:"private_network"`
		}{plan, phase, target})
		return
	}
	updated, err := s.store.GetProject(ctx, p.ID)
	if s.storeError(w, "get project", err, "") {
		return
	}
	// Docker still resolves HostConfig.NetworkMode at restart, even after
	// disconnect. Leave cleanup to project deletion.
	s.audit(r, "project.network", "project", p.ID, p.Name, "phase="+updated.NetworkPhase+" private="+strconv.FormatBool(updated.PrivateNetwork))
	writeJSON(w, 200, toProjectJSON(updated))
}

func (s *Server) networkScope(ctx context.Context, id string) (executor.NetworkScope, error) {
	scope := executor.NetworkScope{Project: id, Apps: map[string]string{}, Databases: map[string]string{}}
	apps, err := s.store.ListApps(ctx, id)
	if err != nil {
		return scope, err
	}
	for _, a := range apps {
		if a.PendingVPC != nil && (a.VPC == nil || *a.PendingVPC == store.ProjectVPC) {
			return scope, errors.New("finish or cancel the pending app network change first")
		}
		if a.VPC == nil {
			scope.Apps[a.ID] = a.CurrentDeploymentID
		}
	}
	dbs, err := s.store.ListProjectDBInstances(ctx, id)
	if err != nil {
		return scope, err
	}
	for _, d := range dbs {
		if d.VPC == nil && d.SwarmService {
			return scope, errors.New("choose Isolated or a named network for the databases that run on Swarm first")
		}
		if d.VPC == nil && d.Shared {
			return scope, errors.New("turn off Accessible from all projects for the database " + d.Name + " first, or choose Isolated or a named network for it")
		}
		if d.VPC == nil {
			scope.Databases[d.ID] = d.WorkerID
		}
	}
	deps, err := s.store.ListUnfinishedDeployments(ctx)
	if err != nil {
		return scope, err
	}
	for _, dep := range deps {
		if _, ok := scope.Apps[dep.AppID]; ok {
			return scope, errors.New("Wait for active deployments to finish")
		}
	}
	ops, err := s.store.ActiveDBOperations(ctx)
	if err != nil {
		return scope, err
	}
	for _, op := range ops {
		if op.ProjectID == id {
			return scope, errors.New("Wait for database operations to finish")
		}
	}
	return scope, nil
}
