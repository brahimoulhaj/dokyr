package services

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	panelconfig "app/internal/config"
	"app/internal/executor"
)

// swarmConnector returns the check that connects the executor to this installation's
// Swarm. It does nothing on a standalone installation. One that is suspended is not
// standalone: a missing overlay file is an error there, not a recovery.
func swarmConnector(cfg panelconfig.Config, ex *executor.Docker) func(context.Context) error {
	return func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		if cfg.Swarm {
			if err := ex.EnableSwarm(ctx); err != nil {
				return fmt.Errorf("enable swarm: %w", err)
			}
			return nil
		}
		id, err := os.ReadFile(filepath.Join(cfg.DataDir, "swarm-overlay"))
		if os.IsNotExist(err) {
			if ex.SwarmError() != nil {
				return errors.New("the swarm-overlay file is missing from the data directory")
			}
			return nil // standalone
		}
		if err != nil {
			return err
		}
		if len(id) == 0 {
			return errors.New("missing hybrid overlay ID")
		}
		if err := ex.RestoreHybrid(ctx, string(id)); err != nil {
			return fmt.Errorf("restore hybrid network: %w", err)
		}
		return nil
	}
}

// repairNetworks reconnects the running containers and the proxy after Swarm came back. It
// tries every interval until both are done, and keeps ex.SwarmRepair current meanwhile.
func repairNetworks(ctx context.Context, interval time.Duration, ex interface {
	ReattachOverlay(context.Context) error
	SetSwarmRepair(error)
}, databases interface {
	Reconcile(context.Context) error
}, px interface {
	Start(context.Context) error
	StartError() error
}, log *slog.Logger) {
	try := func(ctx context.Context, proxy func() error) error {
		err := ex.ReattachOverlay(ctx)
		if err != nil {
			err = fmt.Errorf("reconnect containers: %w", err)
		}
		err = errors.Join(err, databases.Reconcile(ctx))
		if err = errors.Join(err, proxy()); ctx.Err() == nil {
			ex.SetSwarmRepair(err)
		}
		return err
	}
	// Start reconnects the proxy to the project networks and loads its configuration.
	err := try(ctx, func() error {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		return px.Start(ctx)
	})
	if err != nil && ctx.Err() == nil {
		log.Error("networks not repaired after swarm recovery; retrying in the background", "error", err)
		// The proxy's Supervise starts it again; here only its result is read.
		retry(ctx, interval, func(ctx context.Context) error { return try(ctx, px.StartError) }, func(err error) {
			log.Error("networks still not repaired", "error", err)
		})
	}
	if ctx.Err() == nil {
		log.Info("containers and proxy are back on their networks")
	}
}

// retrySwarm calls connect every interval until it succeeds or ctx ends. failed gets each
// problem, so what the owner reads is the current one.
func retrySwarm(ctx context.Context, interval time.Duration, connect func(context.Context) error, failed func(error), log *slog.Logger) {
	retry(ctx, interval, func(ctx context.Context) error {
		err := connect(ctx)
		if err != nil && ctx.Err() == nil {
			failed(err)
		}
		return err
	}, func(err error) { log.Error("swarm still unavailable", "error", err) })
}

// retry calls do every interval until it succeeds or ctx ends. changed gets an error that
// differs from the one before: a repeated one is not worth another log line.
func retry(ctx context.Context, interval time.Duration, do func(context.Context) error, changed func(error)) {
	t := time.NewTicker(interval)
	defer t.Stop()
	last := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		err := do(ctx)
		if err == nil || ctx.Err() != nil {
			return
		}
		if err.Error() != last {
			last = err.Error()
			changed(err)
		}
	}
}
