package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"panel/internal/id"
)

type User struct {
	ID           string
	Email        string
	PasswordHash string
	Role         string // in the organisation the lookup was scoped to; "" when not a member
	// PlatformAdmin runs the server itself: every organisation, the host, updates.
	PlatformAdmin bool
	// Suspended: the organisation the request acts in is suspended (set by the API).
	Suspended bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// userSelect reads a user with their role in one organisation (the first argument).
const userSelect = `SELECT u.id, u.email, u.password_hash,
	COALESCE((SELECT m.role FROM org_members m WHERE m.user_id = u.id AND m.org_id = ?), ''),
	u.platform_admin, u.created_at, u.updated_at FROM users u`

func scanUser(row interface{ Scan(...any) error }) (User, error) {
	var u User
	var created, updated string
	err := row.Scan(&u.ID, &u.Email, &u.PasswordHash, &u.Role, &u.PlatformAdmin, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	u.CreatedAt, u.UpdatedAt = parseTime(created), parseTime(updated)
	return u, err
}

func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

// CreateUser creates a user as a member of the organisation ctx is scoped to (the default
// one for the system), with role. The first user of the panel is its platform admin.
func (s *Store) CreateUser(ctx context.Context, email, passwordHash, role string) (User, error) {
	u := User{ID: id.New(), Email: email, PasswordHash: passwordHash, Role: role}
	ts := now()
	u.CreatedAt, u.UpdatedAt = parseTime(ts), parseTime(ts)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback()
	if err := tx.QueryRowContext(ctx, `SELECT NOT EXISTS (SELECT 1 FROM users)`).Scan(&u.PlatformAdmin); err != nil {
		return User{}, err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO users (id, email, password_hash, role, platform_admin, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		u.ID, u.Email, u.PasswordHash, u.Role, u.PlatformAdmin, ts, ts); err != nil {
		return User{}, conflict(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO org_members (org_id, user_id, role, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		ownerOrg(ctx), u.ID, role, ts, ts); err != nil {
		return User{}, err
	}
	return u, tx.Commit()
}

func (s *Store) GetUserByEmail(ctx context.Context, email string) (User, error) {
	return scanUser(s.db.QueryRowContext(ctx, userSelect+` WHERE u.email = ?`, ownerOrg(ctx), email))
}

func (s *Store) GetUserByID(ctx context.Context, userID string) (User, error) {
	return scanUser(s.db.QueryRowContext(ctx, userSelect+` WHERE u.id = ?`, ownerOrg(ctx), userID))
}

// FirstOwner returns the earliest-created owner of the organisation ctx is scoped to.
func (s *Store) FirstOwner(ctx context.Context) (User, error) {
	org := ownerOrg(ctx)
	return scanUser(s.db.QueryRowContext(ctx, userSelect+`
		WHERE u.id IN (SELECT user_id FROM org_members WHERE org_id = ? AND role = 'owner') ORDER BY u.id LIMIT 1`, org, org))
}

func (s *Store) UpdateUserPassword(ctx context.Context, userID, passwordHash string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?`, passwordHash, now(), userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListUsers returns the members of the organisation ctx is scoped to (the default one for
// the system), oldest first.
func (s *Store) ListUsers(ctx context.Context) ([]User, error) {
	org := ownerOrg(ctx)
	rows, err := s.db.QueryContext(ctx, userSelect+`
		WHERE u.id IN (SELECT user_id FROM org_members WHERE org_id = ?) ORDER BY u.id`, org, org)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// UpdateUserRole changes a member's role in the organisation ctx is scoped to.
func (s *Store) UpdateUserRole(ctx context.Context, userID, role string) error {
	return affected(s.db.ExecContext(ctx, `UPDATE org_members SET role = ?, updated_at = ? WHERE org_id = ? AND user_id = ?`,
		role, now(), ownerOrg(ctx), userID))
}

// TransferOwnership makes toID the owner of the organisation ctx is scoped to and its
// owner fromID an admin, both or neither. ErrNotFound when fromID is not its owner or toID
// is not another of its members.
func (s *Store) TransferOwnership(ctx context.Context, fromID, toID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ts, org := now(), ownerOrg(ctx)
	if err := affected(tx.ExecContext(ctx, `UPDATE org_members SET role = 'admin', updated_at = ?
		WHERE org_id = ? AND user_id = ? AND role = 'owner'`, ts, org, fromID)); err != nil {
		return err
	}
	if err := affected(tx.ExecContext(ctx, `UPDATE org_members SET role = 'owner', updated_at = ?
		WHERE org_id = ? AND user_id = ? AND user_id <> ?`, ts, org, toID, fromID)); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteUser removes a member from the organisation ctx is scoped to. A user left in no
// organisation, and not a platform admin, is deleted: their sessions, API tokens and
// login methods go with them. Their tokens and connected applications in this
// organisation go either way.
func (s *Store) DeleteUser(ctx context.Context, userID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	org := ownerOrg(ctx)
	if err := affected(tx.ExecContext(ctx, `DELETE FROM org_members WHERE org_id = ? AND user_id = ?`, org, userID)); err != nil {
		return err
	}
	for _, q := range []string{
		`DELETE FROM api_tokens WHERE org_id = ? AND user_id = ?`,
		`DELETE FROM oauth_grants WHERE org_id = ? AND user_id = ?`,
	} {
		if _, err := tx.ExecContext(ctx, q, org, userID); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = ? AND platform_admin = 0
		AND NOT EXISTS (SELECT 1 FROM org_members WHERE user_id = ?)`, userID, userID); err != nil {
		return err
	}
	return tx.Commit()
}

// Invite is a pending invitation to join the panel with a role.
type Invite struct {
	ID        string
	OrgID     string // the organisation it joins
	Email     string
	Role      string
	ExpiresAt time.Time
	CreatedAt time.Time
}

const inviteCols = `id, org_id, email, role, expires_at, created_at`

func scanInvite(row interface{ Scan(...any) error }) (Invite, error) {
	var i Invite
	var expires, created string
	err := row.Scan(&i.ID, &i.OrgID, &i.Email, &i.Role, &expires, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return Invite{}, ErrNotFound
	}
	i.ExpiresAt, i.CreatedAt = parseTime(expires), parseTime(created)
	return i, err
}

// SaveInvite stores an invite to the organisation ctx is scoped to for the email,
// replacing an earlier one to the same organisation (and its link).
func (s *Store) SaveInvite(ctx context.Context, email, role, tokenHash, invitedBy string, expiresAt time.Time) (Invite, error) {
	ts := now()
	return scanInvite(s.db.QueryRowContext(ctx, `
		INSERT INTO user_invites (id, org_id, email, role, token_hash, invited_by, expires_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, NULLIF(?, ''), ?, ?, ?)
		ON CONFLICT(org_id, email) DO UPDATE SET role = excluded.role, token_hash = excluded.token_hash,
			invited_by = excluded.invited_by, expires_at = excluded.expires_at, updated_at = excluded.updated_at
		RETURNING `+inviteCols,
		id.New(), ownerOrg(ctx), email, role, tokenHash, invitedBy, fmtTime(expiresAt), ts, ts))
}

// ListInvites returns the pending invites to the organisation ctx is scoped to, newest
// first; expired ones are included.
func (s *Store) ListInvites(ctx context.Context) ([]Invite, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+inviteCols+` FROM user_invites WHERE org_id = ?
		ORDER BY updated_at DESC, id DESC`, ownerOrg(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Invite{}
	for rows.Next() {
		i, err := scanInvite(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

// InviteByToken returns the unexpired invite with this token hash, or ErrNotFound.
func (s *Store) InviteByToken(ctx context.Context, tokenHash string) (Invite, error) {
	return scanInvite(s.db.QueryRowContext(ctx,
		`SELECT `+inviteCols+` FROM user_invites WHERE token_hash = ? AND expires_at > ?`, tokenHash, now()))
}

// DeleteInvite revokes an invite and returns it.
func (s *Store) DeleteInvite(ctx context.Context, inviteID string) (Invite, error) {
	return scanInvite(s.db.QueryRowContext(ctx, `DELETE FROM user_invites WHERE id = ? RETURNING `+inviteCols, inviteID))
}
