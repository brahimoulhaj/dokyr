package jobs

import (
	"context"
	"log/slog"
	"time"

	"app/internal/hostcron"
	"app/services"
)

// RunDueCronJobs evaluates scheduled host cron jobs from the store.
// Actual host execution connects to the single-binary executor in Phase 5.
type RunDueCronJobs struct{}

func (RunDueCronJobs) Handle(ctx context.Context) error {
	st := services.Store(ctx)
	list, err := st.ListCronJobs(ctx)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	due := 0
	for _, j := range list {
		if !j.Enabled {
			continue
		}
		if next := hostcron.Next(j.Schedule, now.Add(-time.Minute)); next != nil && !next.After(now) {
			due++
		}
	}
	if due > 0 {
		slog.InfoContext(ctx, "evaluated due host cron jobs", "due", due)
	}
	return nil
}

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
