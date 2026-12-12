package migrations

import (
	"context"
	"go.laravel.com/db"
)

func createPanelJobs(ctx context.Context) error {
	_, err := db.From(ctx).ExecContext(ctx, `CREATE TABLE panel_jobs (
 id TEXT PRIMARY KEY, org_id TEXT NOT NULL, user_id TEXT NOT NULL, kind TEXT NOT NULL,
 resource TEXT NOT NULL, argument TEXT NOT NULL, label TEXT NOT NULL, href TEXT NOT NULL,
 status TEXT NOT NULL DEFAULT 'queued', step TEXT NOT NULL DEFAULT '',
 created_at INTEGER NOT NULL DEFAULT (unixepoch()), started_at INTEGER, finished_at INTEGER);
 CREATE UNIQUE INDEX panel_jobs_active ON panel_jobs(resource) WHERE finished_at IS NULL;
 CREATE INDEX panel_jobs_user ON panel_jobs(org_id,user_id,finished_at);`)
	return err
}
