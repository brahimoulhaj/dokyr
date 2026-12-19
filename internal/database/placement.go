package database

import (
	"context"
	"errors"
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

func (s *Service) instanceHost(ctx context.Context, id string) (Host, error) {
	d, err := s.st.GetDBInstance(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.host(ctx, d)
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
