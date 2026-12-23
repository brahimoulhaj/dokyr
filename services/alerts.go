package services

import (
	"context"
	"log/slog"
	"time"

	laravel "go.laravel.com"

	"app/internal/hostmetrics"
	"app/internal/notify"
	"app/internal/secret"
	"app/internal/store"
)

// WatchAlerts sends the disk and usage alerts. Only the HTTP server runs it: each process
// would send its own.
var WatchAlerts = laravel.Tick{
	Name:  "watch-alerts",
	Every: time.Minute,
	When:  func(host laravel.Host) bool { return host.IsServer() },
	Run: func(ctx context.Context) error {
		svc := From(ctx)
		var host hostmetrics.Snapshot
		if svc.HostMetrics != nil {
			host = svc.HostMetrics.Snapshot()
		}
		notify.New(Store(ctx), slog.Default(), nil).Check(ctx, host, &svc.firing)
		return nil
	},
}

// sendAlerts is the event hook of every panel store. The sends are background work, so a
// request does not wait for them but the process does before it stops.
func sendAlerts(ctx context.Context, box *secret.Box) func(store.Event) {
	return func(e store.Event) {
		if !notify.Alertable(e) {
			return
		}
		laravel.Background(ctx, func(ctx context.Context) error {
			// A store of its own: the caller's may be on a transaction that has ended.
			notify.New(storeWithSecrets(ctx, box), slog.Default(), nil).Handle(ctx, e)
			return nil
		})
	}
}
