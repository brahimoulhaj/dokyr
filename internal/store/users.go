package store

import (
	"context"
	"database/sql"
	"encoding/json"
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
	// OriginalOwner: the owner of that organisation nobody else can change or remove.
	OriginalOwner bool
	// AllProjects is false for a member limited to ProjectIDs; owners and admins never are.
	AllProjects bool
	ProjectIDs  []string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// memberCols are what an org_members row m says about a user beyond being a member; also
// right for a user who is none (m all NULL, from a left join).
const memberCols = `COALESCE(m.role, ''), COALESCE(m.original_owner, 0), COALESCE(m.all_projects, 1),
	(SELECT json_group_array(mp.project_id) FROM member_projects mp WHERE mp.org_id = m.org_id AND mp.user_id = m.user_id)`

// userSelect reads a user with their role in one organisation (the first argument).
const userSelect = `SELECT u.id, u.email, u.password_hash,
	` + memberCols + `,
	u.platform_admin, u.created_at, u.updated_at FROM users u
	LEFT JOIN org_members m ON m.user_id = u.id AND m.org_id = ?`

func scanUser(row interface{ Scan(...any) error }) (User, error) {
	var u User
	var created, updated, projects string
	err := row.Scan(&u.ID, &u.Email, &u.PasswordHash, &u.Role, &u.OriginalOwner, &u.AllProjects, &projects, &u.PlatformAdmin, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	if err := json.Unmarshal([]byte(projects), &u.ProjectIDs); err != nil {
		return User{}, err
	}
	u.CreatedAt, u.UpdatedAt = parseTime(created), parseTime(updated)
	return u, nil
}

func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

// CreateUser creates a user as a member of the organisation ctx is scoped to (the default
// one for the system), with role and every project. The first owner of an organisation is
// its original one. The first user of the panel and the owners of the default organisation
// are platform admins.
func (s *Store) CreateUser(ctx context.Context, email, passwordHash, role string) (User, error) {
	return s.CreateMember(ctx, email, passwordHash, role, ProjectAccess{All: true})
}

// CreateMember is CreateUser with the projects the member may see. Projects deleted since
// they were chosen are left out.
func (s *Store) CreateMember(ctx context.Context, email, passwordHash, role string, access ProjectAccess) (User, error) {
	uid, ts, org := id.New(), now(), ownerOrg(ctx)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO users (id, email, password_hash, role, platform_admin, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ? OR NOT EXISTS (SELECT 1 FROM users), ?, ?)`,
		uid, email, passwordHash, role, role == roleOwner && org == DefaultOrgID, ts, ts); err != nil {
		return User{}, conflict(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO org_members (org_id, user_id, role, original_owner, created_at, updated_at)
		VALUES (?1, ?2, ?3, ?3 = 'owner' AND NOT EXISTS (SELECT 1 FROM org_members WHERE org_id = ?1 AND original_owner = 1), ?4, ?4)`,
		org, uid, role, ts); err != nil {
		return User{}, err
	}
	if err := setProjectAccess(ctx, tx, org, uid, access); err != nil {
		return User{}, err
	}
	if err := tx.Commit(); err != nil {
		return User{}, err
	}
	return s.GetUserByID(ctx, uid)
}

func (s *Store) GetUserByEmail(ctx context.Context, email string) (User, error) {
	return scanUser(s.db.QueryRowContext(ctx, userSelect+` WHERE u.email = ?`, ownerOrg(ctx), email))
}

func (s *Store) GetUserByID(ctx context.Context, userID string) (User, error) {
	return scanUser(s.db.QueryRowContext(ctx, userSelect+` WHERE u.id = ?`, ownerOrg(ctx), userID))
}

// FirstOwner returns the original owner of the organisation ctx is scoped to.
func (s *Store) FirstOwner(ctx context.Context) (User, error) {
	org := ownerOrg(ctx)
	return scanUser(s.db.QueryRowContext(ctx, userSelect+`
		WHERE u.id IN (SELECT user_id FROM org_members WHERE org_id = ? AND original_owner = 1)`, org, org))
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

// roleOwner is account.RoleOwner, which this package cannot import.
const roleOwner = "owner"

// ProjectAccess is which projects a member sees: all of them, or those with these IDs.
type ProjectAccess struct {
	All bool
	IDs []string
}

// setProjectAccess stores the projects a member of org may see. IDs of projects that are
// not the organisation's are left out.
func setProjectAccess(ctx context.Context, tx *sql.Tx, org, userID string, access ProjectAccess) error {
	if err := affected(tx.ExecContext(ctx, `UPDATE org_members SET all_projects = ?, updated_at = ? WHERE org_id = ? AND user_id = ?`,
		access.All, now(), org, userID)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM member_projects WHERE org_id = ? AND user_id = ?`, org, userID); err != nil {
		return err
	}
	if access.All {
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO member_projects (org_id, user_id, project_id)
		SELECT ?1, ?2, id FROM projects WHERE org_id = ?1 AND id IN (SELECT value FROM json_each(?3))`, org, userID, jsonIDs(access.IDs))
	return err
}

// syncPlatformAdmin makes userID a platform admin when they own the default organisation,
// and takes it away when they do not. Other organisations do not matter here.
func syncPlatformAdmin(ctx context.Context, tx *sql.Tx, org, userID string) error {
	if org != DefaultOrgID {
		return nil
	}
	_, err := tx.ExecContext(ctx, `UPDATE users SET updated_at = ?, platform_admin = EXISTS (
		SELECT 1 FROM org_members m WHERE m.user_id = users.id AND m.org_id = ? AND m.role = 'owner') WHERE id = ?`, now(), org, userID)
	return err
}

// UpdateMember changes a member's role and projects in the organisation ctx is scoped to.
// ErrNotFound when they are not a member, or are its original owner, who is never changed.
func (s *Store) UpdateMember(ctx context.Context, userID, role string, access ProjectAccess) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	org := ownerOrg(ctx)
	// all_projects goes back to 1 first: the new role may be one that is never limited.
	if err := affected(tx.ExecContext(ctx, `UPDATE org_members SET role = ?, all_projects = 1, updated_at = ?
		WHERE org_id = ? AND user_id = ? AND original_owner = 0`, role, now(), org, userID)); err != nil {
		return err
	}
	if err := setProjectAccess(ctx, tx, org, userID, access); err != nil {
		return err
	}
	if err := syncPlatformAdmin(ctx, tx, org, userID); err != nil {
		return err
	}
	return tx.Commit()
}

// TransferOwnership makes toID the original owner of the organisation ctx is scoped to and
// fromID, who is it now, an admin: both or neither. ErrNotFound when fromID is not its
// original owner or toID is not another of its members.
func (s *Store) TransferOwnership(ctx context.Context, fromID, toID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ts, org := now(), ownerOrg(ctx)
	if err := affected(tx.ExecContext(ctx, `UPDATE org_members SET role = 'admin', original_owner = 0, updated_at = ?
		WHERE org_id = ? AND user_id = ? AND original_owner = 1`, ts, org, fromID)); err != nil {
		return err
	}
	if err := affected(tx.ExecContext(ctx, `UPDATE org_members SET role = 'owner', original_owner = 1, all_projects = 1, updated_at = ?
		WHERE org_id = ? AND user_id = ? AND user_id <> ?`, ts, org, toID, fromID)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM member_projects WHERE org_id = ? AND user_id = ?`, org, toID); err != nil {
		return err
	}
	for _, uid := range []string{fromID, toID} {
		if err := syncPlatformAdmin(ctx, tx, org, uid); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteUser removes a member from the organisation ctx is scoped to. A user left in no
// organisation, and not a platform admin, is deleted: their sessions, API tokens and
// login methods go with them. Their tokens and connected applications in this
// organisation go either way. ErrNotFound also for the original owner, who is never removed.
func (s *Store) DeleteUser(ctx context.Context, userID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	org := ownerOrg(ctx)
	if err := affected(tx.ExecContext(ctx, `DELETE FROM org_members WHERE org_id = ? AND user_id = ? AND original_owner = 0`, org, userID)); err != nil {
		return err
	}
	if err := syncPlatformAdmin(ctx, tx, org, userID); err != nil {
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
	Access    ProjectAccess // the projects they will see
	ExpiresAt time.Time
	CreatedAt time.Time
}

const inviteCols = `id, org_id, email, role, all_projects, project_ids, expires_at, created_at`

func scanInvite(row interface{ Scan(...any) error }) (Invite, error) {
	var i Invite
	var expires, created, projects string
	err := row.Scan(&i.ID, &i.OrgID, &i.Email, &i.Role, &i.Access.All, &projects, &expires, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return Invite{}, ErrNotFound
	}
	if err != nil {
		return Invite{}, err
	}
	i.ExpiresAt, i.CreatedAt = parseTime(expires), parseTime(created)
	return i, json.Unmarshal([]byte(projects), &i.Access.IDs)
}

// SaveInvite stores an invite to the organisation ctx is scoped to for the email,
// replacing an earlier one to the same organisation (and its link).
func (s *Store) SaveInvite(ctx context.Context, email, role string, access ProjectAccess, tokenHash, invitedBy string, expiresAt time.Time) (Invite, error) {
	ts := now()
	return scanInvite(s.db.QueryRowContext(ctx, `
		INSERT INTO user_invites (id, org_id, email, role, all_projects, project_ids, token_hash, invited_by, expires_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), ?, ?, ?)
		ON CONFLICT(org_id, email) DO UPDATE SET role = excluded.role, all_projects = excluded.all_projects,
			project_ids = excluded.project_ids, token_hash = excluded.token_hash,
			invited_by = excluded.invited_by, expires_at = excluded.expires_at, updated_at = excluded.updated_at
		RETURNING `+inviteCols,
		id.New(), ownerOrg(ctx), email, role, access.All, jsonIDs(access.IDs), tokenHash, invitedBy, fmtTime(expiresAt), ts, ts))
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
