package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"panel/internal/id"
)

// GitWebhook is a push webhook the panel keeps in a repository of a GitLab connection.
// Secret is encrypted; internal/gitsource reads and writes it.
type GitWebhook struct {
	ID             string
	ConnectionID   string
	Repository     string // full name: group/app
	HookID         int64  // GitLab's id of it; 0 = not made yet
	URL            string // where it was last told to report
	Secret         string
	Error          string    // why the last attempt to make or change it failed
	LastDeliveryAt time.Time // zero: no push was reported yet
	UpdatedAt      time.Time // last attempt
}

const gitWebhookCols = `id, git_source_id, repository, hook_id, url, secret, error, COALESCE(last_delivery_at, ''), updated_at`

func scanGitWebhook(row scanner) (GitWebhook, error) {
	var h GitWebhook
	var delivered, updated string
	err := row.Scan(&h.ID, &h.ConnectionID, &h.Repository, &h.HookID, &h.URL, &h.Secret, &h.Error, &delivered, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return GitWebhook{}, ErrNotFound
	}
	h.LastDeliveryAt, h.UpdatedAt = parseTime(delivered), parseTime(updated)
	return h, err
}

// CreateGitWebhook reserves the webhook of a repository; it is not on GitLab yet.
func (s *Store) CreateGitWebhook(ctx context.Context, connID, repository, secret string) (GitWebhook, error) {
	hid, ts := id.New(), now()
	if _, err := s.db.ExecContext(ctx, `INSERT INTO git_webhooks (id, git_source_id, repository, secret, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		hid, connID, repository, secret, ts, ts); err != nil {
		return GitWebhook{}, conflict(err)
	}
	return s.GetGitWebhook(ctx, hid)
}

func (s *Store) GetGitWebhook(ctx context.Context, webhookID string) (GitWebhook, error) {
	return scanGitWebhook(s.db.QueryRowContext(ctx, `SELECT `+gitWebhookCols+` FROM git_webhooks WHERE id = ?`, webhookID))
}

// GitWebhooks lists the webhooks of a connection, by repository.
func (s *Store) GitWebhooks(ctx context.Context, connID string) ([]GitWebhook, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+gitWebhookCols+` FROM git_webhooks WHERE git_source_id = ? ORDER BY repository`, connID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []GitWebhook{}
	for rows.Next() {
		h, err := scanGitWebhook(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// SaveGitWebhook records an attempt to make or change a webhook on GitLab.
func (s *Store) SaveGitWebhook(ctx context.Context, h GitWebhook) error {
	return affected(s.db.ExecContext(ctx, `UPDATE git_webhooks SET hook_id = ?, url = ?, error = ?, updated_at = ? WHERE id = ?`,
		h.HookID, h.URL, h.Error, now(), h.ID))
}

// NoteGitWebhookDelivery records that GitLab reached the panel through the webhook.
func (s *Store) NoteGitWebhookDelivery(ctx context.Context, webhookID string) error {
	return affected(s.db.ExecContext(ctx, `UPDATE git_webhooks SET last_delivery_at = ? WHERE id = ?`, now(), webhookID))
}

// ClearGitWebhookErrors makes the failed webhooks of a connection be tried again at once.
func (s *Store) ClearGitWebhookErrors(ctx context.Context, connID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE git_webhooks SET error = '', url = '' WHERE git_source_id = ? AND error <> ''`, connID)
	return err
}

func (s *Store) DeleteGitWebhook(ctx context.Context, webhookID string) error {
	return affected(s.db.ExecContext(ctx, `DELETE FROM git_webhooks WHERE id = ?`, webhookID))
}
