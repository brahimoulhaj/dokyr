package migrations

import "go.laravel.com/db"

var All = []db.Migration{
	{Name: "0001_01_01_000000_create_panel_schema", Run: createPanelSchema, NoTransaction: true},
	{Name: "0001_01_01_000001_create_web_sessions_table", Run: createWebSessionsTable},
	{Name: "0001_01_01_000002_create_cache_table", Run: createCacheTable},
	{Name: "0001_01_01_000003_create_jobs_table", Run: createJobsTable},
	{Name: "0001_01_01_000004_create_panel_jobs_table", Run: createPanelJobs},
	{Name: "0001_01_01_000005_add_panel_job_result", Run: addPanelJobResult},
	// Laravel runs each entry once, so new panel migrations need a new entry like this one.
	{Name: "0001_01_01_000006_update_panel_schema_to_69", Run: createPanelSchema, NoTransaction: true},
}
