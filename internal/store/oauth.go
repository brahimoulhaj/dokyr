package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"panel/internal/id"
)

// OAuth scopes a grant may hold. Read answers GET requests only; write is everything the
// user's role may do with an API token.
const (
	OAuthScopeRead  = "read"
	OAuthScopeWrite = "write"
)

// ErrRefreshReused is returned when a refresh token that was already rotated out is
// presented again: someone else holds a copy, so the whole grant has been revoked.
var ErrRefreshReused = errors.New("store: refresh token reused")

// OAuthClient is an application allowed to ask users for access: registered by itself
// (dynamic registration) or known by the URL of its metadata document.
type OAuthClient struct {
	ID           string
	Name         string
	RedirectURIs []string
	MetadataURL  bool // ID is the https URL of the client's metadata document
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// OAuthGrant is one user's approval of one client. Token hashes never leave the store.
type OAuthGrant struct {
	ID               string
	ClientID         string
	ClientName       string
	OrgID            string // the organisation it acts in
	UserID           string
	Scope            string
	Resource         string
	AccessExpiresAt  time.Time
	RefreshExpiresAt time.Time
	LastUsedAt       *time.Time
	CreatedAt        time.Time
}

// OAuthTokens are the hashes and lifetimes of a freshly issued token pair.
type OAuthTokens struct {
	AccessHash       string
	AccessExpiresAt  time.Time
	RefreshHash      string
	RefreshExpiresAt time.Time
}

// CountOAuthClients counts registered clients, so registration can be capped.
func (s *Store) CountOAuthClients(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM oauth_clients`).Scan(&n)
	return n, err
}

// SaveOAuthClient inserts a client, or refreshes the cached name and redirect URIs of one
// with the same ID (a metadata document fetched again).
func (s *Store) SaveOAuthClient(ctx context.Context, c OAuthClient) (OAuthClient, error) {
	uris, err := json.Marshal(c.RedirectURIs)
	if err != nil {
		return OAuthClient{}, err
	}
	ts := now()
	_, err = s.db.ExecContext(ctx, `INSERT INTO oauth_clients (id, name, redirect_uris, metadata_url, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name, redirect_uris = excluded.redirect_uris, updated_at = excluded.updated_at`,
		c.ID, c.Name, string(uris), c.MetadataURL, ts, ts)
	if err != nil {
		return OAuthClient{}, err
	}
	return s.GetOAuthClient(ctx, c.ID)
}

// GetOAuthClient returns a client by ID, or ErrNotFound.
func (s *Store) GetOAuthClient(ctx context.Context, clientID string) (OAuthClient, error) {
	var c OAuthClient
	var uris, created, updated string
	err := s.db.QueryRowContext(ctx, `SELECT id, name, redirect_uris, metadata_url, created_at, updated_at FROM oauth_clients WHERE id = ?`, clientID).
		Scan(&c.ID, &c.Name, &uris, &c.MetadataURL, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return OAuthClient{}, ErrNotFound
	}
	if err != nil {
		return OAuthClient{}, err
	}
	if err := json.Unmarshal([]byte(uris), &c.RedirectURIs); err != nil {
		return OAuthClient{}, err
	}
	c.CreatedAt, c.UpdatedAt = parseTime(created), parseTime(updated)
	return c, nil
}

// CreateOAuthGrant records an approval, in the organisation ctx is scoped to, with its
// first token pair. Grants whose refresh
// token has expired are dropped on the way: nothing can bring them back.
func (s *Store) CreateOAuthGrant(ctx context.Context, clientID, userID, scope, resource string, t OAuthTokens) (OAuthGrant, error) {
	ts := now()
	if _, err := s.db.ExecContext(ctx, `DELETE FROM oauth_grants WHERE refresh_expires_at < ?`, ts); err != nil {
		return OAuthGrant{}, err
	}
	gid := id.New()
	_, err := s.db.ExecContext(ctx, `INSERT INTO oauth_grants (id, org_id, client_id, user_id, scope, resource, access_hash, access_expires_at,
		refresh_hash, refresh_expires_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		gid, ownerOrg(ctx), clientID, userID, scope, resource, t.AccessHash, fmtTime(t.AccessExpiresAt), t.RefreshHash, fmtTime(t.RefreshExpiresAt), ts, ts)
	if err != nil {
		return OAuthGrant{}, err
	}
	return s.oauthGrant(ctx, `g.id = ?`, gid)
}

// OAuthAccess returns the grant holding this access token and its user, with the role
// they have in the grant's organisation. It answers ErrNotFound for an unknown or expired
// token alike.
func (s *Store) OAuthAccess(ctx context.Context, accessHash string) (OAuthGrant, User, error) {
	g, err := s.oauthGrant(ctx, `g.access_hash = ? AND g.access_expires_at > ?`, accessHash, now())
	if err != nil {
		return OAuthGrant{}, User{}, err
	}
	u, err := s.GetUserByID(WithOrg(ctx, g.OrgID), g.UserID)
	if err != nil {
		return OAuthGrant{}, User{}, err
	}
	return g, u, nil
}

// RotateOAuthGrant swaps the grant's tokens for a new pair when refreshHash is its
// current, unexpired refresh token for clientID. A refresh token that was already
// rotated out revokes the grant and answers ErrRefreshReused (RFC 9700 §4.14.2).
func (s *Store) RotateOAuthGrant(ctx context.Context, clientID, refreshHash string, t OAuthTokens) (OAuthGrant, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return OAuthGrant{}, err
	}
	defer tx.Rollback()
	var gid string
	err = tx.QueryRowContext(ctx, `SELECT id FROM oauth_grants WHERE refresh_hash = ? AND client_id = ? AND refresh_expires_at > ?`,
		refreshHash, clientID, now()).Scan(&gid)
	if errors.Is(err, sql.ErrNoRows) {
		res, err := tx.ExecContext(ctx, `DELETE FROM oauth_grants WHERE prev_refresh_hash = ?`, refreshHash)
		if err != nil {
			return OAuthGrant{}, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			if err := tx.Commit(); err != nil {
				return OAuthGrant{}, err
			}
			return OAuthGrant{}, ErrRefreshReused
		}
		return OAuthGrant{}, ErrNotFound
	}
	if err != nil {
		return OAuthGrant{}, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE oauth_grants SET access_hash = ?, access_expires_at = ?, prev_refresh_hash = refresh_hash,
		refresh_hash = ?, refresh_expires_at = ?, updated_at = ? WHERE id = ?`,
		t.AccessHash, fmtTime(t.AccessExpiresAt), t.RefreshHash, fmtTime(t.RefreshExpiresAt), now(), gid)
	if err != nil {
		return OAuthGrant{}, err
	}
	if err := tx.Commit(); err != nil {
		return OAuthGrant{}, err
	}
	return s.oauthGrant(ctx, `g.id = ?`, gid)
}

// RevokeOAuthToken ends the grant that holds this access or refresh token of clientID
// (RFC 7009). An unknown token is not an error: the outcome is the same.
func (s *Store) RevokeOAuthToken(ctx context.Context, clientID, tokenHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM oauth_grants WHERE client_id = ? AND (access_hash = ? OR refresh_hash = ?)`,
		clientID, tokenHash, tokenHash)
	return err
}

// ListOAuthGrants returns a user's connected applications in the organisation ctx is
// scoped to, newest first.
func (s *Store) ListOAuthGrants(ctx context.Context, userID string) ([]OAuthGrant, error) {
	rows, err := s.db.QueryContext(ctx, oauthGrantSelect+` WHERE g.user_id = ? AND g.org_id = ?
		ORDER BY g.created_at DESC, g.id DESC`, userID, ownerOrg(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OAuthGrant{}
	for rows.Next() {
		g, err := scanOAuthGrant(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// DeleteOAuthGrant revokes one of a user's grants; ErrNotFound when the user has none by that ID.
func (s *Store) DeleteOAuthGrant(ctx context.Context, userID, grantID string) (OAuthGrant, error) {
	g, err := s.oauthGrant(ctx, `g.id = ? AND g.user_id = ?`, grantID, userID)
	if err != nil {
		return OAuthGrant{}, err
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM oauth_grants WHERE id = ?`, g.ID); err != nil {
		return OAuthGrant{}, err
	}
	return g, nil
}

// TouchOAuthGrant records a use, at most once a minute per grant.
func (s *Store) TouchOAuthGrant(ctx context.Context, grantID string) error {
	ts := now()
	_, err := s.db.ExecContext(ctx, `UPDATE oauth_grants SET last_used_at = ?, updated_at = ?
		WHERE id = ? AND (last_used_at IS NULL OR last_used_at < ?)`, ts, ts, grantID, fmtTime(time.Now().Add(-time.Minute)))
	return err
}

const oauthGrantSelect = `SELECT g.id, g.client_id, c.name, g.org_id, g.user_id, g.scope, g.resource, g.access_expires_at,
	g.refresh_expires_at, g.last_used_at, g.created_at FROM oauth_grants g JOIN oauth_clients c ON c.id = g.client_id`

func (s *Store) oauthGrant(ctx context.Context, where string, args ...any) (OAuthGrant, error) {
	g, err := scanOAuthGrant(s.db.QueryRowContext(ctx, oauthGrantSelect+` WHERE `+where, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return OAuthGrant{}, ErrNotFound
	}
	return g, err
}

func scanOAuthGrant(row interface{ Scan(...any) error }) (OAuthGrant, error) {
	var g OAuthGrant
	var access, refresh, created string
	var lastUsed sql.NullString
	if err := row.Scan(&g.ID, &g.ClientID, &g.ClientName, &g.OrgID, &g.UserID, &g.Scope, &g.Resource, &access, &refresh, &lastUsed, &created); err != nil {
		return OAuthGrant{}, err
	}
	g.AccessExpiresAt, g.RefreshExpiresAt, g.CreatedAt = parseTime(access), parseTime(refresh), parseTime(created)
	if lastUsed.Valid {
		t := parseTime(lastUsed.String)
		g.LastUsedAt = &t
	}
	return g, nil
}
