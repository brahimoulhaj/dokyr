package services

import (
	"context"
	"log/slog"
	"time"

	"github.com/moby/moby/client"

	"app/internal/brand"
	panelconfig "app/internal/config"
	"app/internal/store"
	"app/internal/update"
)

// newUpdater sets up self-updates. Without a Docker client it returns nil and the UI says
// updates are unavailable.
func newUpdater(ctx context.Context, cfg panelconfig.Config, st *store.Store, log *slog.Logger) *update.Service {
	cli, err := client.New(client.FromEnv)
	if err != nil {
		log.Warn("self-update disabled", "error", err)
		return nil
	}
	return update.New(update.Options{
		Docker:  cli,
		DataDir: cfg.DataDir,
		Version: brand.Version,
		Log:     log,
		Busy: func(ctx context.Context) (bool, error) {
			n, err := st.CountActiveDeployments(ctx)
			return n > 0, err
		},
		OnResult: func(r update.Result) { recordUpdateResult(ctx, st, r, log) },
	})
}

// startUpdater checks for updates every hour and installs them when Settings says so.
func (s *Services) startUpdater(ctx context.Context, cfg panelconfig.Config, st *store.Store) {
	updater := newUpdater(ctx, cfg, st, slog.Default())
	if updater == nil {
		return
	}
	s.Updater = updater
	go func() {
		updater.Detect(ctx)
		updater.Run(ctx, time.Hour, func(ctx context.Context) bool {
			v, _, _ := st.GetSetting(ctx, store.SettingUpdateAuto)
			return v == "true"
		})
	}()
}

// recordUpdateResult turns a helper result into an activity event, once per result
// (remembered across restarts in a setting).
func recordUpdateResult(ctx context.Context, st *store.Store, r update.Result, log *slog.Logger) {
	stamp := r.FinishedAt.UTC().Format(time.RFC3339Nano)
	if seen, _, _ := st.GetSetting(ctx, store.SettingUpdateSeen); seen == stamp {
		return
	}
	// Activity shows one organisation's events, so the server's go to the one every install has.
	event := store.Event{OrgID: store.DefaultOrgID, Actor: "system", Action: "panel.updated", TargetType: "panel", TargetName: r.To, Detail: r.From + " → " + r.To}
	if !r.OK {
		event.Action, event.Detail = "panel.update_failed", r.Error
	}
	if err := st.AddEvent(ctx, event); err != nil {
		log.Error("record update event", "error", err)
		return
	}
	if err := st.SetSetting(ctx, store.SettingUpdateSeen, stamp); err != nil {
		log.Error("remember update result", "error", err)
	}
}
