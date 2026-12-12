package migrations

import (
	"context"
	"go.laravel.com/db"
)

func addPanelJobResult(ctx context.Context) error {
	_, err := db.From(ctx).ExecContext(ctx, `ALTER TABLE panel_jobs ADD COLUMN result TEXT`)
	return err
}
