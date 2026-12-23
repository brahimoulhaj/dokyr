package streams

import (
	"time"

	"go.laravel.com/web"

	"app/handlers/metrics"
	"app/internal/store"
	"app/services"
)

// Live sends invalidations only. Resource reads still go through their normal
// team-scoped handlers. Host samples are restricted to the overview.
func Live(r *web.Request) *web.Response {
	svc := services.From(r)
	overview := r.URL.Query().Get("overview") == "1" && metrics.HostVisible(r)
	return (web.EventStream{KeepAlive: 15 * time.Second, WithoutEndEvent: true, Stream: func(send func(web.Event) error) error {
		sub, stop := store.PanelChanges.Subscribe()
		defer stop()
		// Periodically reauthorize long-lived connections.
		expiry := time.NewTimer(10 * time.Minute)
		defer expiry.Stop()
		changes := []string{"host", "docker", "connected"}
		for {
			topics := map[string]bool{}
			for _, change := range changes {
				switch change {
				case "host":
					if overview && svc.HostMetrics != nil {
						if data := svc.HostMetrics.Snapshot(); !data.CollectedAt.IsZero() {
							if err := send(web.Event{Name: "host", Data: data}); err != nil {
								return err
							}
						}
					}
				case "docker":
					if overview && svc.DockerStats != nil {
						if data := svc.DockerStats.Snapshot(); !data.CheckedAt.IsZero() {
							data.Mode = services.Panel(r).Mode()
							if err := send(web.Event{Name: "docker", Data: data}); err != nil {
								return err
							}
						}
					}
				case "apps", "deployments", "app_health_checks", "projects":
					topics["apps"] = true
					if change == "deployments" {
						topics["queue"] = true
					}
				case "db_operations", "db_instances", "db_backups", "backup_policies", "db_databases", "db_users", "db_user_grants":
					topics["database"] = true
					if change == "db_operations" {
						topics["queue"] = true
					}
				case "panel_jobs":
					topics["queue"] = true
				case "agent_instances", "agents":
					topics["agents"] = true
					topics["queue"] = true
				case "mail_domains", "mail_accounts", "mail":
					topics["mail"] = true
				case "connected", "volume_backups", "metrics_samples", "provision", "settings", "routes":
					topics[change] = true
				}
			}
			if len(topics) > 0 {
				if err := send(web.Event{Name: "change", Data: topics}); err != nil {
					return err
				}
			}
			select {
			case <-r.Done():
				return nil
			case <-expiry.C:
				return nil
			case <-sub.Ready:
				// Coalesce bursts of writes, including Docker image pull progress.
				select {
				case <-r.Done():
					return nil
				case <-time.After(200 * time.Millisecond):
				}
				changes = sub.Drain()
			}
		}
	}}).Response()
}
