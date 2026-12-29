package store

import (
	"context"
	"database/sql"
	"errors"
)

// Shared databases: a database instance its team opened to the apps of all its projects.
// Its container joins the networks of those apps, which stay apart from each other. The
// organisation is always read from the instance's project, never from the caller, so
// background jobs are held to the same border as requests.

// SetDBInstanceShared opens the instance to every project of its organisation, or closes
// it. ErrConflict when it cannot be shared: on a worker, a Swarm service, or on the
// server's shared network; a *DBNameTaken when a shared one has its name.
func (s *Store) SetDBInstanceShared(ctx context.Context, did string, shared bool) error {
	return s.setDBInstanceShared(ctx, did, shared, shared)
}

// KeepDBInstanceShared marks an instance as shared again after closing it failed. It does
// not look at its name: what is still open must never show as closed.
func (s *Store) KeepDBInstanceShared(ctx context.Context, did string) error {
	return s.setDBInstanceShared(ctx, did, true, false)
}

func (s *Store) setDBInstanceShared(ctx context.Context, did string, shared, checkName bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if checkName {
		d, err := scanDBInstance(tx.QueryRowContext(ctx, `SELECT `+dbInstanceCols+` FROM db_instances WHERE id = ?`, did))
		if err != nil {
			return err
		}
		if err := dbNameFree(ctx, tx, did, d.Name, d.ProjectID, nil, true); err != nil {
			return err
		}
	}
	res, err := tx.ExecContext(ctx, `UPDATE db_instances SET shared=?1, updated_at=?2
 WHERE id=?3 AND (?1=0 OR (swarm_service=0 AND worker_id=''
 AND (vpc IS NOT NULL OR EXISTS(SELECT 1 FROM projects WHERE id=db_instances.project_id AND private_network=1 AND network_phase=''))))`, shared, now(), did)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrConflict
	}
	return tx.Commit()
}

// SetDBInstanceProblem replaces the message shown on a running instance, if it is still
// from: another problem is not overwritten, nor the state of an operation under way.
func (s *Store) SetDBInstanceProblem(ctx context.Context, did, from, to string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE db_instances SET error=?, updated_at=? WHERE id=? AND status='running' AND error=?`, to, now(), did, from)
	return err
}

// ProjectOrg is the organisation a project belongs to.
func (s *Store) ProjectOrg(ctx context.Context, project string) (string, error) {
	var org string
	err := s.db.QueryRowContext(ctx, `SELECT org_id FROM projects WHERE id=?`, project).Scan(&org)
	if errors.Is(err, sql.ErrNoRows) || err == nil && org == "" {
		return "", ErrNotFound
	}
	return org, err
}

// HasSharedDatabase tells whether an organisation shares any database.
func (s *Store) HasSharedDatabase(ctx context.Context, org string) (bool, error) {
	var has bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM db_instances d JOIN projects p ON p.id=d.project_id
 WHERE d.shared=1 AND p.org_id=?)`, org).Scan(&has)
	return has, err
}

// AppNetworks lists, for each app of an organisation, the keys of the networks it is on or
// joins with its next deployment. An app on a legacy shared network has none: the apps of
// every organisation are on that one, so nothing may be opened to it.
func (s *Store) AppNetworks(ctx context.Context, org string) (map[string][]string, error) {
	if org == "" {
		return nil, ErrNotFound
	}
	rows, err := s.db.QueryContext(ctx, `SELECT a.id, a.project_id, a.vpc, a.pending_vpc, p.private_network
 FROM apps a JOIN projects p ON p.id=a.project_id WHERE p.org_id=?`, org)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var id, project string
		var vpc, pending *string
		var private bool
		if err := rows.Scan(&id, &project, &vpc, &pending, &private); err != nil {
			return nil, err
		}
		keys := []string{}
		for i, v := range []*string{vpc, pending} {
			switch {
			case v == nil && i == 0 && private:
				keys = append(keys, project)
			case v == nil:
			case *v == ProjectVPC:
				if private {
					keys = append(keys, project)
				}
			case *v == "":
				keys = append(keys, "I"+id)
			default:
				keys = append(keys, vpcKey(org, *v))
			}
		}
		out[id] = keys
	}
	return out, rows.Err()
}
