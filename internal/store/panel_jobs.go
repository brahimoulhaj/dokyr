package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"app/internal/id"
)

// Argument holds identifiers only. Credentials are resolved at execution time.
type PanelJob struct {
	Result    json.RawMessage `json:"result,omitempty"`
	ID        string          `json:"id"`
	OrgID     string          `json:"-"`
	UserID    string          `json:"-"`
	Resource  string          `json:"-"`
	Argument  string          `json:"-"`
	Kind      string          `json:"kind"`
	Label     string          `json:"label"`
	Href      string          `json:"href"`
	Status    string          `json:"status"`
	Step      string          `json:"step"`
	CreatedAt time.Time       `json:"created_at"`
	StartedAt *time.Time      `json:"started_at,omitempty"`
}

func (s *Store) QueuePanelJob(ctx context.Context, j PanelJob) (string, error) {
	j.ID = id.New()
	if j.Resource == "" {
		j.Resource = j.ID
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO panel_jobs(id,org_id,user_id,kind,resource,argument,label,href) VALUES(?,?,?,?,?,?,?,?)`, j.ID, ownerOrg(ctx), j.UserID, j.Kind, j.Resource, j.Argument, j.Label, j.Href)
	return j.ID, conflict(err)
}

func (s *Store) ClaimPanelJob(ctx context.Context) (j PanelJob, err error) {
	err = s.db.QueryRowContext(ctx, `UPDATE panel_jobs SET status='running',started_at=unixepoch()
 WHERE id=(SELECT id FROM panel_jobs WHERE status='queued' ORDER BY created_at,id LIMIT 1)
 RETURNING id,org_id,user_id,kind,resource,argument,label,href`).Scan(&j.ID, &j.OrgID, &j.UserID, &j.Kind, &j.Resource, &j.Argument, &j.Label, &j.Href)
	return
}

func (s *Store) RecoverPanelJobs(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `UPDATE panel_jobs SET status='failed',argument='',step='Interrupted by panel restart',finished_at=unixepoch() WHERE status='running' OR (status='queued' AND kind IN ('backup.restore','backup.inspect'))`)
	return err
}

func (s *Store) UpdatePanelJob(ctx context.Context, id, status, step string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE panel_jobs SET argument=CASE WHEN ?='failed' THEN '' ELSE argument END,status=?,step=?,finished_at=CASE WHEN ?!='running' THEN unixepoch() END WHERE id=? AND status='running'`, status, status, step, status, id)
	return err
}

func (s *Store) PrunePanelJobs(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM panel_jobs WHERE finished_at < unixepoch()-86400`)
	return err
}

func (s *Store) PanelJobs(ctx context.Context, user string) ([]PanelJob, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,kind,label,href,status,step,created_at,started_at,result FROM panel_jobs WHERE user_id=? AND org_id=? AND (finished_at IS NULL OR finished_at>=unixepoch()-600) ORDER BY created_at DESC,id DESC`, user, ownerOrg(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PanelJob{}
	for rows.Next() {
		var j PanelJob
		var created int64
		var result []byte
		var started sql.NullInt64
		if err := rows.Scan(&j.ID, &j.Kind, &j.Label, &j.Href, &j.Status, &j.Step, &created, &started, &result); err != nil {
			return nil, err
		}
		j.Result = result
		j.CreatedAt = time.Unix(created, 0).UTC()
		if started.Valid {
			at := time.Unix(started.Int64, 0).UTC()
			j.StartedAt = &at
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (s *Store) ActiveCronJobs(ctx context.Context) ([]PanelJob, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.id,j.name,r.started_at FROM cron_job_runs r JOIN cron_jobs j ON j.id=r.job_id WHERE r.finished_at IS NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jobs []PanelJob
	for rows.Next() {
		var id, name, started string
		if err := rows.Scan(&id, &name, &started); err != nil {
			return nil, err
		}
		at := parseTime(started)
		jobs = append(jobs, PanelJob{ID: id, Label: "Cron · " + name, Href: "/cron", Kind: "cron", Status: "running", CreatedAt: at, StartedAt: &at})
	}
	return jobs, rows.Err()
}

func (s *Store) SavePanelJobResult(ctx context.Context, id string, result any) error {
	data, err := json.Marshal(result)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "UPDATE panel_jobs SET result=? WHERE id=? AND status='running'", string(data), id)
	return err
}
