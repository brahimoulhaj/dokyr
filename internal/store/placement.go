package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

func (a App) WorkerEligible() bool {
	if len(a.Processes)+len(a.Ports) > 0 || a.SourceType != SourceImage {
		return false
	}
	for _, m := range a.Mounts {
		if m.Type != "volume" {
			return false
		}
	}
	return true
}

func (s *Store) VolumeHome(ctx context.Context, volume string) (string, error) {
	var home string
	err := s.db.QueryRowContext(ctx, "SELECT home FROM volume_homes WHERE volume=?", volume).Scan(&home)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return home, err
}

func (s *Store) ClaimVolume(ctx context.Context, volume, home string) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO volume_homes(volume,home) VALUES(?,?) ON CONFLICT(volume) DO NOTHING", volume, home)
	if err != nil {
		return err
	}
	got, err := s.VolumeHome(ctx, volume)
	if err != nil {
		return err
	}
	if got != home {
		return errors.New("volume is pinned to another server")
	}
	return nil
}

func (s *Store) CheckHome(ctx context.Context, a App, target string) error {
	for _, m := range a.Mounts {
		if m.Type != "volume" {
			continue
		}
		home, err := s.VolumeHome(ctx, m.Source)
		if err != nil {
			return err
		}
		if home == "" && a.CurrentDeploymentID != "" {
			home = "manager"
		}
		if !strings.HasPrefix(target, "worker:") {
			target = "manager"
		}
		if home != "" && home != target {
			return errors.New("migrate the volume before changing its server")
		}
	}
	return nil
}
