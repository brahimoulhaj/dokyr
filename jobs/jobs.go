package jobs

var All = []any{
	RunDueCronJobs{},
	CollectMetrics{},
	CheckAppHealth{},
	RunBackupSchedules{},
	CheckUpdates{},
}
