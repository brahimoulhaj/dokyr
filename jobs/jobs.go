package jobs

var All = []any{
	CollectMetrics{},
	CheckAppHealth{},
	RunBackupSchedules{},
	CheckUpdates{},
}
