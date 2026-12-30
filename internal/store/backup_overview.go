package store

import (
	"context"
	"encoding/json"
	"time"
)

// BackupResult is how one backup ended, or that it is still going ("running").
type BackupResult struct {
	Status string    `json:"status"` // "running", "succeeded" or "failed"
	Error  string    `json:"error"`
	At     time.Time `json:"at"`
	Size   int64     `json:"size"`
}

// DatabaseBackupState is what the Backup page shows of one database server.
type DatabaseBackupState struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Engine      string         `json:"engine"`
	ProjectID   string         `json:"project_id"`
	ProjectName string         `json:"project_name"`
	Policies    []BackupPolicy `json:"policies"`
	Last        *BackupResult  `json:"last"`         // the newest one, whatever became of it
	LastSuccess *BackupResult  `json:"last_success"` // the newest one that can be restored
}

// VolumeApp is an app that mounts a volume.
type VolumeApp struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ProjectID   string `json:"project_id"`
	ProjectName string `json:"project_name"`
}

// VolumeBackupState is what the Backup page shows of one named volume, with the apps that
// mount it: a backup taken from any of them covers it.
type VolumeBackupState struct {
	Volume         string        `json:"volume"`
	Apps           []VolumeApp   `json:"apps"`
	S3ConnectionID string        `json:"s3_connection_id"` // of the newest backup
	Last           *BackupResult `json:"last"`
	LastSuccess    *BackupResult `json:"last_success"`
}

// DatabaseBackupStates lists the database servers of the organisation that can be backed
// up (Redis cannot), by project and name, with their schedules and newest backups.
func (s *Store) DatabaseBackupStates(ctx context.Context) ([]DatabaseBackupState, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT i.id, i.name, i.engine, p.id, p.name FROM db_instances i JOIN projects p ON p.id = i.project_id
		WHERE `+projectScope+` AND i.engine <> 'redis' ORDER BY p.name COLLATE NOCASE, i.name, i.id`, inScope(ctx)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DatabaseBackupState{}
	at := map[string]int{}
	for rows.Next() {
		d := DatabaseBackupState{Policies: []BackupPolicy{}}
		if err := rows.Scan(&d.ID, &d.Name, &d.Engine, &d.ProjectID, &d.ProjectName); err != nil {
			return nil, err
		}
		at[d.ID] = len(out)
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	policies, err := s.db.QueryContext(ctx, `SELECT `+policyColumns+` FROM backup_policies ORDER BY database_name`)
	if err != nil {
		return nil, err
	}
	defer policies.Close()
	for policies.Next() {
		p, err := scanBackupPolicy(policies)
		if err != nil {
			return nil, err
		}
		if i, ok := at[p.InstanceID]; ok {
			out[i].Policies = append(out[i].Policies, p)
		}
	}
	if err := policies.Err(); err != nil {
		return nil, err
	}

	// The newest backup of each server, and its newest good one; oldest first, so that the
	// newest is what stays in Last. A backup's record is made when its operation starts.
	backups, err := s.db.QueryContext(ctx, `SELECT b.instance_id, o.status, o.error, b.created_at, b.size_bytes, b.ready
		FROM db_backups b JOIN db_operations o ON o.id = b.id WHERE b.id IN (
			SELECT MAX(id) FROM db_backups GROUP BY instance_id UNION
			SELECT MAX(x.id) FROM db_backups x JOIN db_operations y ON y.id = x.id WHERE x.ready = 1 AND y.status = 'succeeded' GROUP BY x.instance_id)
		ORDER BY b.id`)
	if err != nil {
		return nil, err
	}
	defer backups.Close()
	for backups.Next() {
		var instance, created string
		var ready bool
		var r BackupResult
		if err := backups.Scan(&instance, &r.Status, &r.Error, &created, &r.Size, &ready); err != nil {
			return nil, err
		}
		i, ok := at[instance]
		if !ok {
			continue
		}
		r.At = parseTime(created)
		if r.Status != "failed" && r.Status != "succeeded" {
			r.Status = "running"
		}
		out[i].Last = &r
		if r.Status == "succeeded" && ready {
			out[i].LastSuccess = &r
		}
	}
	return out, backups.Err()
}

// VolumeBackupStates lists the named volumes the apps of the organisation mount, by
// project and app, with their newest backups. volumes names the volumes of an app.
func (s *Store) VolumeBackupStates(ctx context.Context, volumes func(App) []string) ([]VolumeBackupState, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT a.id, a.name, a.mounts, p.id, p.name FROM apps a JOIN projects p ON p.id = a.project_id
		WHERE `+projectScope+` AND a.mounts <> '[]' ORDER BY p.name COLLATE NOCASE, a.name, a.id`, inScope(ctx)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VolumeBackupState{}
	at := map[string]int{}
	for rows.Next() {
		var a VolumeApp
		var mounts string
		var app App
		if err := rows.Scan(&a.ID, &a.Name, &mounts, &a.ProjectID, &a.ProjectName); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(mounts), &app.Mounts); err != nil {
			return nil, err
		}
		for _, v := range volumes(app) {
			i, ok := at[v]
			if !ok {
				i = len(out)
				at[v] = i
				out = append(out, VolumeBackupState{Volume: v})
			}
			out[i].Apps = append(out[i].Apps, a)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Backups of apps that are gone are left out: they cannot be restored.
	backups, err := s.db.QueryContext(ctx, `WITH mine AS (
			SELECT b.id, b.volume, b.status FROM volume_backups b JOIN apps a ON a.id = b.app_id JOIN projects p ON p.id = a.project_id
			WHERE `+projectScope+`)
		SELECT volume, s3_connection_id, status, error, created_at, size_bytes FROM volume_backups WHERE id IN (
			SELECT MAX(id) FROM mine GROUP BY volume UNION
			SELECT MAX(id) FROM mine WHERE status = 'ready' GROUP BY volume)
		ORDER BY id`, inScope(ctx)...)
	if err != nil {
		return nil, err
	}
	defer backups.Close()
	for backups.Next() {
		var volume, connection, created string
		var r BackupResult
		if err := backups.Scan(&volume, &connection, &r.Status, &r.Error, &created, &r.Size); err != nil {
			return nil, err
		}
		i, ok := at[volume]
		if !ok {
			continue
		}
		r.At = parseTime(created)
		out[i].S3ConnectionID = connection
		if r.Status == VolumeBackupReady {
			r.Status = "succeeded"
			out[i].LastSuccess = &r
		}
		out[i].Last = &r
	}
	return out, backups.Err()
}
