package migrations

import (
	"context"

	"go.laravel.com/db"

	"app/internal/store"
)

// The panel's own migrations still own its tables, users included. Running them here
// gives fresh installs and test databases the same schema the panel builds at startup;
// on a database the panel already migrated, nothing is pending.
func createPanelSchema(ctx context.Context) error {
	_, err := store.MigrateDB(ctx, db.From(ctx).Pool())

	return err
}
