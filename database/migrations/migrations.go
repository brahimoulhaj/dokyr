package migrations

import "go.laravel.com/db"

var All = []db.Migration{
	{Name: "0001_01_01_000000_create_panel_schema", Run: createPanelSchema, NoTransaction: true},
	{Name: "0001_01_01_000001_create_web_sessions_table", Run: createWebSessionsTable},
	{Name: "0001_01_01_000002_create_cache_table", Run: createCacheTable},
	{Name: "0001_01_01_000003_create_jobs_table", Run: createJobsTable},
}
