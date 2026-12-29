package store

import (
	"context"
	"crypto/sha256"
	"fmt"
	"regexp"
)

var vpcName = regexp.MustCompile("^[a-z][a-z0-9-]{0,47}$")

func ValidVPC(v *string) bool { return v == nil || *v == "" || vpcName.MatchString(*v) }

// Resolve from the stored owner, including for jobs without a session.
// Keys are uppercase to round-trip through Docker network inspection.
func (s *Store) WorkloadNetwork(ctx context.Context, project, id string, vpc *string) (string, error) {
	if vpc == nil {
		return s.ProjectNetwork(ctx, project)
	}
	if *vpc == "" {
		return "I" + id, nil
	}
	var org string
	if err := s.db.QueryRowContext(ctx, "SELECT org_id FROM projects WHERE id=?", project).Scan(&org); err != nil {
		return "", err
	}
	return vpcKey(org, *vpc), nil
}

// vpcKey is the network key of a named VPC: the same name is another network in another
// organisation.
func vpcKey(org, vpc string) string {
	hash := sha256.Sum256([]byte(org + "\x00" + vpc))
	return fmt.Sprintf("V%X", hash[:16])
}

func (s *Store) VPCs(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT vpc FROM apps JOIN projects ON projects.id=apps.project_id WHERE org_id=? AND vpc<>''
 UNION SELECT pending_vpc AS vpc FROM apps JOIN projects ON projects.id=apps.project_id WHERE org_id=? AND pending_vpc<>''
 UNION SELECT vpc FROM db_instances JOIN projects ON projects.id=db_instances.project_id WHERE org_id=? AND vpc<>'' ORDER BY vpc`, ownerOrg(ctx), ownerOrg(ctx), ownerOrg(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// VPC peers can belong to different projects. Limit discovery to resources
// visible to the same tenant even when deployment runs as a background job.
func (s *Store) PeerScope(ctx context.Context, project string) (context.Context, error) {
	var org string
	if err := s.db.QueryRowContext(ctx, "SELECT org_id FROM projects WHERE id=?", project).Scan(&org); err != nil {
		return nil, err
	}
	if org == "" || OrgFrom(ctx) != "" && OrgFrom(ctx) != org {
		return nil, ErrNotFound
	}
	return WithOrg(ctx, org), nil
}

func SameNetwork(project string, vpc *string, otherProject string, other *string) bool {
	if vpc == nil {
		return other == nil && project == otherProject
	}
	return *vpc != "" && other != nil && *other == *vpc
}

func (s *Store) AppPeers(ctx context.Context, app App) ([]App, error) {
	if app.VPC == nil {
		apps, err := s.ListApps(ctx, app.ProjectID)
		out := []App{}
		for _, a := range apps {
			if a.VPC == nil {
				out = append(out, a)
			}
		}
		return out, err
	}
	if *app.VPC == "" {
		return []App{app}, nil
	}
	scoped, err := s.PeerScope(ctx, app.ProjectID)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,name,port FROM apps WHERE vpc=? AND project_id IN (SELECT id FROM projects WHERE org_id=?)`, *app.VPC, OrgFrom(scoped))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var apps []App
	for rows.Next() {
		var a App
		if err := rows.Scan(&a.ID, &a.Name, &a.Port); err != nil {
			return nil, err
		}
		apps = append(apps, a)
	}
	return apps, rows.Err()
}

// CleanupWorkloadNetwork runs only after the workload has been deleted.
// Keep a named network for peers in other projects, including stopped peers.
func (s *Store) CleanupWorkloadNetwork(ctx context.Context, project, id string, vpc *string, remove func(context.Context, string) error) error {
	if vpc == nil {
		return nil
	}
	key, err := s.WorkloadNetwork(ctx, project, id, vpc)
	if err != nil {
		return err
	}
	if *vpc != "" {
		var used bool
		err := s.db.QueryRowContext(ctx, `SELECT EXISTS(
 SELECT 1 FROM apps WHERE vpc=? AND project_id IN (SELECT id FROM projects WHERE org_id=(SELECT org_id FROM projects WHERE id=?))
 UNION ALL SELECT 1 FROM db_instances WHERE vpc=? AND project_id IN (SELECT id FROM projects WHERE org_id=(SELECT org_id FROM projects WHERE id=?)))`, *vpc, project, *vpc, project).Scan(&used)
		if err != nil || used {
			return err
		}
	}
	return remove(ctx, key)
}

// StageAppVPC preserves live membership until the deployment switches traffic.
// A nil target cancels a pending change. An empty string means isolation.
func (s *Store) StageAppVPC(ctx context.Context, a App, target *string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE apps SET
 vpc=CASE WHEN current_deployment_id IS NULL THEN COALESCE(?,vpc) ELSE vpc END,
 pending_vpc=CASE WHEN current_deployment_id IS NOT NULL AND ? IS NOT vpc THEN ? END, updated_at=?
 WHERE id=? AND vpc IS ? AND pending_vpc IS ?
 AND NOT EXISTS(SELECT 1 FROM deployments WHERE app_id=? AND status IN ('queued','running'))
 AND EXISTS(SELECT 1 FROM projects WHERE id=apps.project_id AND network_phase='')`, target, target, target, now(), a.ID, a.VPC, a.PendingVPC, a.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrConflict
	}
	return nil
}

// SwitchAppNetwork updates both the live deployment pointer and membership.
// Route rollback uses the same transaction to restore the previous values.
func (s *Store) SwitchAppNetwork(ctx context.Context, a App, dep, state string, reverse bool) error {
	from, to := a.VPC, a.PendingVPC
	var pending *string
	if reverse {
		from, to, pending = to, from, to
	}
	return affected(s.db.ExecContext(ctx, `UPDATE apps SET current_deployment_id=NULLIF(?,''),desired_state=?,vpc=?,pending_vpc=?,updated_at=? WHERE id=? AND vpc IS ?`, dep, state, to, pending, now(), a.ID, from))
}

func (s *Store) SetStoppedDBPlacement(ctx context.Context, d DBInstance, vpc *string, swarm bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := placementNameFree(ctx, tx, d, vpc); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE db_instances SET vpc=?,swarm_service=?,require_volume=1,updated_at=?
 WHERE id=? AND project_id=? AND status='stopped' AND desired_state='stopped' AND (shared=0 OR ?=0)
 AND vpc IS ? AND swarm_service=? AND NOT EXISTS(SELECT 1 FROM db_operations WHERE instance_id=? AND status IN ('queued','running'))
 AND EXISTS(SELECT 1 FROM projects WHERE id=db_instances.project_id AND network_phase='')`, vpc, swarm, now(), d.ID, d.ProjectID, swarm, d.VPC, d.SwarmService, d.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrConflict
	}
	return tx.Commit()
}
