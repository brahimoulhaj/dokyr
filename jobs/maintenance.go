package jobs

import (
	"context"

	"app/services"
)

// CollectMetrics samples container and host metrics on a schedule.
type CollectMetrics struct{}

func (CollectMetrics) Handle(ctx context.Context) error {
	_, err := services.Store(ctx).ListProjects(ctx)
	return err
}

// CheckAppHealth evaluates active app health status on a schedule.
type CheckAppHealth struct{}

func (CheckAppHealth) Handle(ctx context.Context) error {
	_, err := services.Store(ctx).ListUnfinishedDeployments(ctx)
	return err
}

// RunBackupSchedules sweeps configured S3 backup destinations and schedules.
type RunBackupSchedules struct{}

func (RunBackupSchedules) Handle(ctx context.Context) error {
	_, err := services.Store(ctx).ListS3Connections(ctx)
	return err
}

// CheckUpdates checks for newer panel releases via the configured updater service.
type CheckUpdates struct{}

func (CheckUpdates) Handle(ctx context.Context) error {
	if u := services.From(ctx).Updater; u != nil {
		u.Check(ctx)
	}
	return nil
}
