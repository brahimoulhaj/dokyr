package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"panel/internal/executor"
	"panel/internal/store"
	"panel/internal/wireguard"
)

type SwarmManager interface {
	ServiceHosts(context.Context) (map[string]executor.ServicePlacement, error)
	SwarmNodes(context.Context) ([]executor.SwarmNode, error)
	SetWorkerAvailability(ctx context.Context, id, version, availability string) error
}

func (s *Server) SetSwarm(manager SwarmManager, replicas int) {
	s.swarm = manager
	s.swarmReplicas = replicas
}

func (s *Server) handleNodes(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	nodes := []executor.SwarmNode{}
	manager := s.manager()
	degraded := s.swarmProblem() // then nodes and tasks are shown as far as Docker answers
	if manager != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		var err error
		nodes, err = manager.SwarmNodes(ctx)
		if err != nil && degraded != "" {
			nodes = []executor.SwarmNode{}
		} else if err != nil {
			writeError(w, 503, "swarm_unavailable", "Cannot read Swarm nodes")
			return
		}
	}
	var apps []store.AppRuntime
	if manager != nil {
		var err error
		apps, err = s.store.AppRuntimes(r.Context())
		if err != nil {
			s.internal(w, "list app runtimes", err)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		hosts, err := manager.ServiceHosts(ctx)
		if err != nil && degraded == "" {
			writeError(w, 503, "swarm_unavailable", "Cannot read Swarm nodes")
			return
		}
		for i := range apps {
			a := &apps[i]
			a.Hosts = hosts[a.Service].Running
			a.DesiredHosts = hosts[a.Service].Desired
			if !a.Eligible || a.Persistent && !strings.HasPrefix(a.Runtime, "worker:") {
				a.Runtime = "standalone"
			} else if s.mode() == "swarm" && (a.Runtime == "" || a.Runtime == "standalone") {
				a.Runtime = "swarm"
				a.Swarm = true
			} else if a.Runtime == "" {
				a.Runtime = "standalone"
			}
		}
	}
	prepare := ""
	if s.mode() == "hybrid" && s.wgKey() != "" {
		prepare = wireguard.Prepare()
	}
	writeJSON(w, 200, map[string]any{"wireguard_prepare": prepare, "enabled": manager != nil, "nodes": nodes, "apps": apps, "replicas": max(1, s.swarmReplicas), "mode": s.mode(), "degraded": degraded, "repairing": s.swarmRepair()})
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
