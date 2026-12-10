package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// The panel's `sessions` table holds its API sessions, so Laravel's go in `web_sessions`
// (SESSION_TABLE). User IDs are ULID strings.
func createWebSessionsTable(ctx context.Context) error {
	return schema.Create(ctx, "web_sessions", func(table *schema.Blueprint) {
		table.String("id").Primary()
		table.String("user_id").Nullable().Index()
		table.String("ip_address").Length(45).Nullable()
		table.Text("user_agent").Nullable()
		table.LongText("payload")
		table.Timestamp("last_activity").Index()
	})
}
