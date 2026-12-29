package database

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/moby/moby/api/types/container"

	"panel/internal/executor"
	"panel/internal/store"
)

func (s *Service) host(ctx context.Context, d store.DBInstance) (Host, error) {
	if d.WorkerID == "" {
		return s.ex, nil
	}
	remote, err := s.Workers.Host(ctx, d.WorkerID)
	if err != nil {
		return nil, err
	}
	return remote, nil
}

func (s *Service) instanceHost(ctx context.Context, id string) (Host, string, error) {
	d, err := s.st.GetDBInstance(ctx, id)
	if err != nil {
		return nil, "", err
	}
	h, err := s.host(ctx, d)
	return h, runtimeName(d), err
}

// The sampler uses manager containers plus the database engines on their
// assigned workers. A disconnected worker must not mask other samples.
type MetricsHost struct {
	*executor.Docker
	Databases *Service
}

func (m MetricsHost) ListContainers(ctx context.Context) ([]executor.Container, error) {
	list, err := m.Docker.ListContainers(ctx)
	if err != nil {
		return nil, err
	}
	dbs, err := m.Databases.st.ListDBInstances(ctx)
	if err != nil {
		return nil, err
	}
	for _, d := range dbs {
		if d.WorkerID == "" {
			continue
		}
		host, err := m.Databases.host(ctx, d)
		if err != nil {
			continue
		}
		c, err := host.InspectContainer(ctx, ContainerName(d.ID))
		if err == nil && c.Kind == executor.KindDatabase && c.ResourceID == d.ID {
			c.ID = "worker-db:" + d.ID
			list = append(list, c)
		}
	}
	return list, nil
}
func (m MetricsHost) ContainerStats(ctx context.Context, id string) (container.StatsResponse, error) {
	if db, ok := strings.CutPrefix(id, "worker-db:"); ok {
		d, err := m.Databases.st.GetDBInstance(ctx, db)
		if err != nil || d.WorkerID == "" {
			return container.StatsResponse{}, errors.New("database placement unavailable")
		}
		remote, err := m.Databases.Workers.Host(ctx, d.WorkerID)
		if err != nil {
			return container.StatsResponse{}, err
		}
		return remote.ContainerStats(ctx, ContainerName(db))
	}
	return m.Docker.ContainerStats(ctx, id)
}

func verifyPlacement(ctx context.Context, h Host, d store.DBInstance) error {
	verifier, ok := h.(interface {
		VerifyDatabaseVolume(context.Context, string, bool) error
	})
	if !ok || (d.SwarmService && d.WorkerID != "") {
		return fmt.Errorf("%w: this database host does not support runtime changes", ErrInvalid)
	}
	if err := verifier.VerifyDatabaseVolume(ctx, VolumeName(d.ID), d.SwarmService); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	return nil
}

// ConfigureStopped only replaces the engine. The next Start reuses its existing
// local volume, credentials and DNS alias. No worker-to-manager data transfer.
func (s *Service) ConfigureStopped(ctx context.Context, id string, vpc *string, swarm *bool) (store.DBInstance, error) {
	if !s.acquire(id) {
		return store.DBInstance{}, ErrBusy
	}
	defer s.release(id)
	d, err := s.st.GetDBInstance(ctx, id)
	if err != nil {
		return d, err
	}
	if d.Status != "stopped" || d.DesiredState != store.StateStopped {
		return d, fmt.Errorf("%w: stop the database before changing its network or runtime", ErrInvalid)
	}
	p, err := s.st.GetProject(ctx, d.ProjectID)
	if err != nil {
		return d, err
	}
	if p.NetworkPhase != "" {
		return d, ErrBusy
	}
	next := d
	if vpc != nil {
		next.VPC = vpc
		if *vpc == store.ProjectVPC {
			if !p.OwnNetwork() {
				return d, fmt.Errorf("%w: this project has no private network", ErrInvalid)
			}
			next.VPC = nil
		}
	}
	if swarm != nil {
		next.SwarmService = *swarm
	}
	if next.Shared && next.SwarmService {
		return d, fmt.Errorf("%w: turn off Accessible from all projects before running this database on Swarm", ErrInvalid)
	}
	// Before its container is removed.
	if err := s.st.CheckDBPlacementName(ctx, d, next.VPC); err != nil {
		return d, err
	}
	h, err := s.host(ctx, d)
	if err != nil {
		return d, err
	}
	if err := verifyPlacement(ctx, h, next); err != nil {
		return d, err
	}
	if d.SwarmService && !next.SwarmService {
		if err := verifyPlacement(ctx, h, d); err != nil {
			return d, err
		}
	}
	c, err := h.InspectContainer(ctx, runtimeName(d))
	if err == nil {
		if c.ResourceID != id || c.Kind != executor.KindDatabase || c.Running || c.State != "exited" && c.State != "created" {
			return d, ErrBusy
		}
		if err := h.RemoveContainer(ctx, c.ID, false); err != nil {
			return d, err
		}
	} else if !errors.Is(err, executor.ErrNotFound) {
		return d, err
	}
	if err := s.st.SetStoppedDBPlacement(context.WithoutCancel(ctx), d, next.VPC, next.SwarmService); err != nil {
		return d, err
	}
	if d.VPC != nil && (next.VPC == nil || *d.VPC != *next.VPC) {
		if cleaner, ok := s.ex.(interface {
			RemoveProjectNetworks(context.Context, string) error
		}); ok {
			_ = s.st.CleanupWorkloadNetwork(ctx, d.ProjectID, d.ID, d.VPC, cleaner.RemoveProjectNetworks)
		}
	}
	return s.st.GetDBInstance(ctx, id)
}
