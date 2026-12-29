package store

import (
	"context"
	"database/sql"
	"errors"
)

// In an app's variables ${db.NAME.…} means the database of that name on the app's network,
// else the one of that name accessible from all projects (see database.ResolveEnvironment).
// So a name is used once per project, once per VPC and once among the shared databases of an
// organisation. The first is an index. The two others are checked here when a database is
// created, renamed, shared or put on a VPC, and not by an index: panels from before the
// check may hold such pairs, which keep working until one of the two is renamed.

// DBNameTaken says which database already has a name. It is an ErrConflict.
type DBNameTaken struct {
	Name    string
	Project string // the name of the project the other database is in
	VPC     string // the VPC both would be on; "" when both would be shared
}

func (e *DBNameTaken) Error() string {
	if e.VPC != "" {
		return "the network " + e.VPC + " already has a database named " + e.Name + ", in project " + e.Project
	}
	return "a database named " + e.Name + " is already accessible from all projects, in project " + e.Project
}

func (e *DBNameTaken) Is(target error) bool { return target == ErrConflict }

// rowQuerier is the database or a transaction on it.
type rowQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// dbNameFree answers a *DBNameTaken when another database of the project's organisation has
// this name on the VPC, or with shared, among the shared ones. A change passes only what it
// changes, so that a pair from before the check does not stand in the way of others.
func dbNameFree(ctx context.Context, db rowQuerier, did, name, project string, vpc *string, shared bool) error {
	on := ""
	if vpc != nil {
		on = *vpc // an isolated database has no neighbours
	}
	taken := &DBNameTaken{Name: name}
	var same bool
	err := db.QueryRowContext(ctx, `SELECT p.name, d.vpc IS NOT NULL AND d.vpc=?1 AND ?1<>'' AS same
 FROM db_instances d JOIN projects p ON p.id=d.project_id
 WHERE d.id<>?2 AND d.name=?3 AND p.org_id=(SELECT org_id FROM projects WHERE id=?4)
 AND (d.vpc=?1 AND ?1<>'' OR d.shared=1 AND ?5) ORDER BY same DESC, d.id LIMIT 1`, on, did, name, project, shared).Scan(&taken.Project, &same)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if same {
		taken.VPC = on
	}
	return taken
}

// CheckDBPlacementName answers a *DBNameTaken when d cannot go on a VPC because of its name:
// for a look before the work that SetStoppedDBPlacement, which checks again, concludes.
func (s *Store) CheckDBPlacementName(ctx context.Context, d DBInstance, vpc *string) error {
	return placementNameFree(ctx, s.db, d, vpc)
}

func placementNameFree(ctx context.Context, db rowQuerier, d DBInstance, vpc *string) error {
	if vpc == nil || d.VPC != nil && *d.VPC == *vpc {
		return nil
	}
	return dbNameFree(ctx, db, d.ID, d.Name, d.ProjectID, vpc, false)
}

// RenameDBInstance changes the name an instance is shown and referenced by. Its container,
// volume, host name and credentials are named after its ID and stay as they are.
func (s *Store) RenameDBInstance(ctx context.Context, did, name string) (DBInstance, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return DBInstance{}, err
	}
	defer tx.Rollback()
	d, err := scanDBInstance(tx.QueryRowContext(ctx, `SELECT `+dbInstanceCols+` FROM db_instances WHERE id = ?`, did))
	if err != nil || d.Name == name {
		return d, err
	}
	if err := dbNameFree(ctx, tx, did, name, d.ProjectID, d.VPC, d.Shared); err != nil {
		return DBInstance{}, err
	}
	if err := affected(tx.ExecContext(ctx, `UPDATE db_instances SET name = ?, updated_at = ? WHERE id = ?`, name, now(), did)); err != nil {
		return DBInstance{}, err
	}
	if err := tx.Commit(); err != nil {
		return DBInstance{}, err
	}
	return s.GetDBInstance(ctx, did)
}
