package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"panel/internal/executor"
	"panel/internal/store"
)

type SwarmManager interface {
	SwarmNodes(context.Context) ([]executor.SwarmNode, error)
	SetWorkerAvailability(ctx context.Context, id, version, availability string) error
}

func (s *Server) SetSwarm(manager SwarmManager) { s.swarm = manager }

func (s *Server) handleNodes(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	nodes := []executor.SwarmNode{}
	manager := s.manager()
	if manager != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		var err error
		nodes, err = manager.SwarmNodes(ctx)
		if err != nil {
			writeError(w, 503, "swarm_unavailable", "Cannot read Swarm nodes")
			return
		}
	}
	var apps []store.AppRuntime
	if manager != nil && s.mode() == "hybrid" {
		var err error
		apps, err = s.store.AppRuntimes(r.Context())
		if err != nil {
			s.internal(w, "list app runtimes", err)
			return
		}
	}
	writeJSON(w, 200, map[string]any{"enabled": manager != nil, "nodes": nodes, "apps": apps, "mode": s.mode()})
}

func (s *Server) handleNodeAvailability(w http.ResponseWriter, r *http.Request) {
	manager := s.manager()
	if manager == nil {
		writeError(w, 409, "swarm_disabled", "Swarm is disabled")
		return
	}
	var in struct {
		Availability string `json:"availability"`
		Version      string `json:"version"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Version == "" || (in.Availability != "active" && in.Availability != "pause" && in.Availability != "drain") {
		writeError(w, 400, "invalid_availability", "Provide a node version and a valid availability")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	id := r.PathValue("id")
	err := manager.SetWorkerAvailability(ctx, id, in.Version, in.Availability)
	if errors.Is(err, executor.ErrNodeChanged) || errors.Is(err, executor.ErrNotFound) {
		writeError(w, 409, "worker_changed", "Refresh the worker list and try again")
		return
	}
	if err != nil {
		writeError(w, 503, "swarm_unavailable", "Cannot update Swarm worker")
		return
	}
	s.audit(r, "worker.availability", "worker", id, id, in.Availability)
	w.WriteHeader(http.StatusNoContent)
}
