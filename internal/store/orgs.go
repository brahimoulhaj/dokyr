package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"panel/internal/id"
)

// DefaultOrgID is the organisation every install has: the one a single-company panel
// uses, and the one an install from before organisations was moved into.
const DefaultOrgID = "00000000000000000000000000"

// Organisation scoping travels in the context. A request acts in one organisation, set
// by the API once it knows who is calling (WithOrg); every store function that lists or
// creates something an organisation owns reads it from there:
//
//   - lists return that organisation's rows only;
//   - creates stamp it on the new row.
//
// A context without an organisation is the system's own: the deployer, the proxy
// configuration, the scheduler and other background work see every organisation, and
// create in the default one. Lookups by ID are not filtered here: the API checks that
// an ID named in a request belongs to the caller's organisation before any handler runs
// (internal/api/scope.go), using OrgOf.
//
// A member who may see only some projects narrows it further (WithProjects): lists of
// what lives in projects then hold those projects' rows only.

type orgKey struct{}

// WithOrg scopes the store calls made with ctx to one organisation, and lifts a limit to
// some of its projects set earlier (WithProjects).
func WithOrg(ctx context.Context, orgID string) context.Context {
	if limitFrom(ctx) != "" {
		ctx = context.WithValue(ctx, projectsKey{}, "")
	}
	return context.WithValue(ctx, orgKey{}, orgID)
}

// OrgFrom is the organisation ctx is scoped to; "" for the system.
func OrgFrom(ctx context.Context) string {
	o, _ := ctx.Value(orgKey{}).(string)
	return o
}

// ownerOrg is the organisation a row created with ctx belongs to.
func ownerOrg(ctx context.Context) string {
	if o := OrgFrom(ctx); o != "" {
		return o
	}
	return DefaultOrgID
}

// inOrg is the argument pair of an "(? = ” OR <col> = ?)" filter: every row for the
// system, the organisation's rows otherwise.
func inOrg(ctx context.Context) []any {
	o := OrgFrom(ctx)
	return []any{o, o}
}

type projectsKey struct{}

// WithProjects limits the store calls made with ctx, after WithOrg, to these projects of
// the organisation and what is in them: for a member who may see only some. No IDs means
// no project at all.
func WithProjects(ctx context.Context, ids []string) context.Context {
	return context.WithValue(ctx, projectsKey{}, jsonIDs(ids))
}

// ProjectLimited reports whether ctx is limited to some projects.
func ProjectLimited(ctx context.Context) bool { return limitFrom(ctx) != "" }

// limitFrom is the JSON array of the projects ctx is limited to; "" when it is not.
func limitFrom(ctx context.Context) string {
	l, _ := ctx.Value(projectsKey{}).(string)
	return l
}

func jsonIDs(ids []string) string {
	if len(ids) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(ids) // strings always marshal
	return string(b)
}

// inScope is inOrg(ctx), then the projects ctx is limited to, twice in the same way: the
// arguments of the filters below.
func inScope(ctx context.Context) []any {
	l := limitFrom(ctx)
	return append(inOrg(ctx), l, l)
}

// Filters taking inScope(ctx) as arguments: on a project p of the query, or on a column
// holding a project or an app ID.
const (
	limitIDs       = `(SELECT value FROM json_each(NULLIF(?, '')))`
	projectScope   = `(? = '' OR p.org_id = ?) AND (? = '' OR p.id IN ` + limitIDs + `)`
	projectInScope = `(? = '' OR %[1]s IN (SELECT id FROM projects WHERE org_id = ?)) AND (? = '' OR %[1]s IN ` + limitIDs + `)`
	appInScope     = `(? = '' OR %[1]s IN (SELECT a.id FROM apps a JOIN projects p ON p.id = a.project_id WHERE p.org_id = ?))
		AND (? = '' OR %[1]s IN (SELECT id FROM apps WHERE project_id IN ` + limitIDs + `))`
)

// Organisation statuses.
const (
	OrgActive    = "active"
	OrgSuspended = "suspended"
)

// Organization is one customer of the panel.
type Organization struct {
	ID        string
	Name      string
	Slug      string
	Status    string
	Role      string // the caller's role in it, when listed for a user
	CreatedAt time.Time
}

const orgCols = `o.id, o.name, o.slug, o.status, o.created_at`

func scanOrg(row scanner, extra ...any) (Organization, error) {
	var o Organization
	var created string
	err := row.Scan(append([]any{&o.ID, &o.Name, &o.Slug, &o.Status, &created}, extra...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return Organization{}, ErrNotFound
	}
	o.CreatedAt = parseTime(created)
	return o, err
}

// CreateOrganization creates an organisation with ownerID as its owner. ErrConflict when
// the slug is taken.
func (s *Store) CreateOrganization(ctx context.Context, name, slug, ownerID string) (Organization, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Organization{}, err
	}
	defer tx.Rollback()
	oid, ts := id.New(), now()
	if _, err := tx.ExecContext(ctx, `INSERT INTO organizations (id, name, slug, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		oid, name, slug, ts, ts); err != nil {
		return Organization{}, conflict(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO org_members (org_id, user_id, role, original_owner, created_at, updated_at) VALUES (?, ?, 'owner', 1, ?, ?)`,
		oid, ownerID, ts, ts); err != nil {
		return Organization{}, err
	}
	if err := tx.Commit(); err != nil {
		return Organization{}, err
	}
	return s.GetOrganization(ctx, oid)
}

func (s *Store) GetOrganization(ctx context.Context, orgID string) (Organization, error) {
	return scanOrg(s.db.QueryRowContext(ctx, `SELECT `+orgCols+` FROM organizations o WHERE o.id = ?`, orgID))
}

// ListOrganizations returns every organisation, oldest first: for platform admins.
func (s *Store) ListOrganizations(ctx context.Context) ([]Organization, error) {
	return s.listOrgs(ctx, `SELECT `+orgCols+`, '' FROM organizations o ORDER BY o.id`)
}

// UserOrganizations returns the organisations userID is a member of, with their role,
// oldest first.
func (s *Store) UserOrganizations(ctx context.Context, userID string) ([]Organization, error) {
	return s.listOrgs(ctx, `SELECT `+orgCols+`, m.role FROM organizations o
		JOIN org_members m ON m.org_id = o.id WHERE m.user_id = ? ORDER BY o.id`, userID)
}

func (s *Store) listOrgs(ctx context.Context, query string, args ...any) ([]Organization, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Organization{}
	for rows.Next() {
		var role string
		o, err := scanOrg(rows, &role)
		if err != nil {
			return nil, err
		}
		o.Role = role
		out = append(out, o)
	}
	return out, rows.Err()
}

// SetOrganizationStatus suspends or reactivates an organisation.
func (s *Store) SetOrganizationStatus(ctx context.Context, orgID, status string) error {
	return affected(s.db.ExecContext(ctx, `UPDATE organizations SET status = ?, updated_at = ? WHERE id = ?`, status, now(), orgID))
}

// MemberRole is userID's role in orgID; ErrNotFound when they are not a member.
func (s *Store) MemberRole(ctx context.Context, orgID, userID string) (string, error) {
	var role string
	err := s.db.QueryRowContext(ctx, `SELECT role FROM org_members WHERE org_id = ? AND user_id = ?`, orgID, userID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return role, err
}

// Membership gives u their role in orgID and the projects they see there; ErrNotFound when
// they are not a member.
func (s *Store) Membership(ctx context.Context, orgID string, u User) (User, error) {
	var projects string
	err := s.db.QueryRowContext(ctx, `SELECT `+memberCols+` FROM org_members m WHERE m.org_id = ? AND m.user_id = ?`, orgID, u.ID).
		Scan(&u.Role, &u.OriginalOwner, &u.AllProjects, &projects)
	if errors.Is(err, sql.ErrNoRows) {
		return u, ErrNotFound
	}
	if err != nil {
		return u, err
	}
	u.ProjectIDs = nil
	return u, json.Unmarshal([]byte(projects), &u.ProjectIDs)
}

// AddMember makes userID a member of orgID with role, or changes their role.
func (s *Store) AddMember(ctx context.Context, orgID, userID, role string) error {
	ts := now()
	_, err := s.db.ExecContext(ctx, `INSERT INTO org_members (org_id, user_id, role, created_at, updated_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(org_id, user_id) DO UPDATE SET role = excluded.role, updated_at = excluded.updated_at`,
		orgID, userID, role, ts, ts)
	return err
}

// SetPlatformAdmin gives or takes away the right to run the server itself.
func (s *Store) SetPlatformAdmin(ctx context.Context, userID string, admin bool) error {
	return affected(s.db.ExecContext(ctx, `UPDATE users SET platform_admin = ?, updated_at = ? WHERE id = ?`, admin, now(), userID))
}

// Kinds of resource an API path can name, for OrgOf.
const (
	KindProject             = "project"
	KindApp                 = "app"
	KindDatabase            = "database"
	KindDeployment          = "deployment"
	KindDatabaseOperation   = "database_operation"
	KindRoute               = "route"
	KindRedirect            = "redirect"
	KindHost                = "host"
	KindRegistry            = "registry"
	KindGitSource           = "git_source"
	KindS3Connection        = "s3_connection"
	KindNotificationChannel = "notification_channel"
	KindAlertRule           = "alert_rule"
	KindAPIToken            = "api_token"
	KindOAuthGrant          = "oauth_grant"
	KindVolumeBackup        = "volume_backup"
	KindInvite              = "invite"
	KindMailDomain          = "mail_domain"
	KindMailAccount         = "mail_account"
	KindMailForward         = "mail_forward"
	KindAgent               = "agent"
)

// orgOf is how each kind finds its organisation: a query taking the ID, answering one org_id.
var orgOf = map[string]string{
	KindProject:           `SELECT org_id FROM projects WHERE id = ?`,
	KindApp:               `SELECT p.org_id FROM apps a JOIN projects p ON p.id = a.project_id WHERE a.id = ?`,
	KindDatabase:          `SELECT p.org_id FROM db_instances d JOIN projects p ON p.id = d.project_id WHERE d.id = ?`,
	KindDeployment:        `SELECT p.org_id FROM deployments d JOIN apps a ON a.id = d.app_id JOIN projects p ON p.id = a.project_id WHERE d.id = ?`,
	KindDatabaseOperation: `SELECT p.org_id FROM db_operations o JOIN projects p ON p.id = o.project_id WHERE o.id = ?`,
	KindRoute:             `SELECT p.org_id FROM routes r JOIN apps a ON a.id = r.app_id JOIN projects p ON p.id = a.project_id WHERE r.id = ?`,
	KindRedirect:          `SELECT org_id FROM redirects WHERE id = ?`,
	// A hostname is an organisation's when one of its routes or redirects uses it.
	KindHost: `SELECT p.org_id FROM routes r JOIN apps a ON a.id = r.app_id JOIN projects p ON p.id = a.project_id WHERE r.hostname = ?1
		UNION SELECT org_id FROM redirects WHERE hostname = ?1 LIMIT 1`,
	KindRegistry:            `SELECT org_id FROM registries WHERE id = ?`,
	KindGitSource:           `SELECT org_id FROM git_sources WHERE id = ?`,
	KindS3Connection:        `SELECT org_id FROM s3_connections WHERE id = ?`,
	KindNotificationChannel: `SELECT org_id FROM notification_channels WHERE id = ?`,
	KindAlertRule:           `SELECT c.org_id FROM alert_rules r JOIN notification_channels c ON c.id = r.channel_id WHERE r.id = ?`,
	KindAPIToken:            `SELECT org_id FROM api_tokens WHERE id = ?`,
	KindOAuthGrant:          `SELECT org_id FROM oauth_grants WHERE id = ?`,
	KindVolumeBackup:        `SELECT org_id FROM volume_backups WHERE id = ?`,
	KindInvite:              `SELECT org_id FROM user_invites WHERE id = ?`,
	KindMailDomain:          `SELECT org_id FROM mail_domains WHERE id = ?`,
	KindMailAccount:         `SELECT org_id FROM mail_accounts WHERE id = ?`,
	KindMailForward:         `SELECT org_id FROM mail_forwards WHERE id = ?`,
	KindAgent:               `SELECT org_id FROM agent_instances WHERE id = ?`,
}

// inProjects is how each kind that lives in projects says whether a member limited to some
// may see it: a query taking the ID (?1) and the JSON array of those projects (?2). A kind
// that is not here belongs to the whole organisation.
var inProjects = map[string]string{
	KindProject:           `SELECT ?1 IN (SELECT value FROM json_each(?2))`,
	KindApp:               `SELECT EXISTS (SELECT 1 FROM apps WHERE id = ?1 AND project_id IN (SELECT value FROM json_each(?2)))`,
	KindDatabase:          `SELECT EXISTS (SELECT 1 FROM db_instances WHERE id = ?1 AND project_id IN (SELECT value FROM json_each(?2)))`,
	KindDeployment:        `SELECT EXISTS (SELECT 1 FROM deployments d JOIN apps a ON a.id = d.app_id WHERE d.id = ?1 AND a.project_id IN (SELECT value FROM json_each(?2)))`,
	KindDatabaseOperation: `SELECT EXISTS (SELECT 1 FROM db_operations WHERE id = ?1 AND project_id IN (SELECT value FROM json_each(?2)))`,
	KindRoute:             `SELECT EXISTS (SELECT 1 FROM routes r JOIN apps a ON a.id = r.app_id WHERE r.id = ?1 AND a.project_id IN (SELECT value FROM json_each(?2)))`,
	KindVolumeBackup:      `SELECT EXISTS (SELECT 1 FROM volume_backups b JOIN apps a ON a.id = b.app_id WHERE b.id = ?1 AND a.project_id IN (SELECT value FROM json_each(?2)))`,
	// A redirect goes with the hostname it leads to.
	KindRedirect: `SELECT EXISTS (SELECT 1 FROM redirects WHERE id = ?1 AND target IN (` + limitedHosts + `))`,
	// A hostname answers for all its routes: every one of them has to be visible.
	KindHost: `SELECT ?1 IN (` + limitedHosts + `) OR EXISTS (SELECT 1 FROM redirects WHERE hostname = ?1 AND target IN (` + limitedHosts + `))`,
	// A rule for every app or database concerns projects they do not see.
	KindAlertRule: `SELECT EXISTS (SELECT 1 FROM alert_rules WHERE id = ?1 AND target_id IN (
		SELECT id FROM apps WHERE project_id IN (SELECT value FROM json_each(?2)) UNION
		SELECT id FROM db_instances WHERE project_id IN (SELECT value FROM json_each(?2))))`,
}

// limitedHosts are the hostnames whose routes are all in the projects of ?2.
const limitedHosts = `SELECT r.hostname FROM routes r JOIN apps a ON a.id = r.app_id GROUP BY r.hostname
	HAVING MIN(a.project_id IN (SELECT value FROM json_each(?2))) = 1`

// InProjects reports whether resources of this kind belong to a project, so that InOrg
// answers for a member limited to some.
func InProjects(kind string) bool { return inProjects[kind] != "" }

// OrgOf is the organisation the resource of this kind and ID belongs to; ErrNotFound
// when there is no such resource.
func (s *Store) OrgOf(ctx context.Context, kind, resourceID string) (string, error) {
	q, ok := orgOf[kind]
	if !ok {
		return "", fmt.Errorf("store: no organisation lookup for %q", kind)
	}
	var org string
	err := s.db.QueryRowContext(ctx, q, resourceID).Scan(&org)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return org, err
}

// InOrg is nil when the resource exists in the organisation ctx is scoped to (or ctx is
// the system's) and, for a kind that lives in projects, in one ctx is limited to.
// ErrNotFound otherwise: for IDs a request names, such as the registry of a new app.
func (s *Store) InOrg(ctx context.Context, kind, resourceID string) error {
	org, err := s.OrgOf(ctx, kind, resourceID)
	if err != nil {
		return err
	}
	if want := OrgFrom(ctx); want != "" && org != want {
		return ErrNotFound
	}
	q, limit := inProjects[kind], limitFrom(ctx)
	if q == "" || limit == "" {
		return nil
	}
	var visible bool
	if err := s.db.QueryRowContext(ctx, q, resourceID, limit).Scan(&visible); err != nil {
		return err
	}
	if !visible {
		return ErrNotFound
	}
	return nil
}
