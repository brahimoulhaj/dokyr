package commands

import (
	"context"

	"go.laravel.com/schedule"

	"app/jobs"
)

func Schedule(ctx context.Context, s *schedule.Schedule) {
	s.Job(jobs.RunDueCronJobs{}).EveryMinute().WithoutOverlapping()
	s.Job(jobs.CollectMetrics{}).EveryMinute().WithoutOverlapping()
	s.Job(jobs.CheckAppHealth{}).EveryMinute().WithoutOverlapping()
	s.Job(jobs.RunBackupSchedules{}).EveryFifteenMinutes().WithoutOverlapping()
	s.Job(jobs.CheckUpdates{}).Hourly().WithoutOverlapping()
}
