package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"

	"panel/internal/secret"
)

func hookHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// NewDeployHookToken returns a random token for an app's deploy webhook.
func NewDeployHookToken() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b) // never fails: crypto/rand ends the program instead
	return hex.EncodeToString(b)
}

// sealHook is the stored form of a webhook token.
func (s *Store) sealHook(token string) (string, error) {
	if s.box == nil {
		return token, nil
	}
	return s.box.Encrypt([]byte(token))
}

// SetAppDeployHook turns the app's deploy webhook on with token (a new token replaces
// the old one, which stops working), or off when token is empty.
func (s *Store) SetAppDeployHook(ctx context.Context, appID, token string) error {
	if token == "" {
		return affected(s.db.ExecContext(ctx,
			`UPDATE apps SET deploy_hook_hash = NULL, deploy_hook = NULL, updated_at = ? WHERE id = ?`, now(), appID))
	}
	sealed, err := s.sealHook(token)
	if err != nil {
		return err
	}
	return affected(s.db.ExecContext(ctx,
		`UPDATE apps SET deploy_hook_hash = ?, deploy_hook = ?, updated_at = ? WHERE id = ?`, hookHash(token), sealed, now(), appID))
}

// AppDeployHook returns the app's webhook token; "" when the webhook is off.
func (s *Store) AppDeployHook(ctx context.Context, appID string) (string, error) {
	var stored sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT deploy_hook FROM apps WHERE id = ?`, appID).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil || !stored.Valid {
		return "", err
	}
	if !secret.IsSealed(stored.String) {
		return stored.String, nil
	}
	if s.box == nil {
		return "", errors.New("deploy hook is encrypted, and the store has no secret key")
	}
	plain, err := s.box.Decrypt(stored.String)
	return string(plain), err
}

// AppByDeployHook finds the app whose webhook token is token; ErrNotFound for an unknown
// token or an app with its webhook off.
func (s *Store) AppByDeployHook(ctx context.Context, token string) (App, error) {
	if token == "" {
		return App{}, ErrNotFound
	}
	return s.scanApp(s.db.QueryRowContext(ctx, `SELECT `+appCols+` FROM apps WHERE deploy_hook_hash = ?`, hookHash(token)))
}

// SetAppImage changes an image app's image (a webhook deploying a new tag).
func (s *Store) SetAppImage(ctx context.Context, appID, image string) error {
	return affected(s.db.ExecContext(ctx,
		`UPDATE apps SET image = ?, updated_at = ? WHERE id = ? AND source_type = ?`, image, now(), appID, SourceImage))
}
