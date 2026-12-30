package store

import (
	"context"
	"crypto/sha256"
	"fmt"
	"regexp"
	"slices"
)

var vpcName = regexp.MustCompile("^[a-z][a-z0-9-]{0,47}$")

// ProjectVPC asks for the private network of the workload's project. The column keeps NULL
// for it, which in a project without one means the server's shared network, so it is only
// written after a look at the project. As a pending change it is stored as it is.
const ProjectVPC = "@project"

// networkOf is the vpc column of a workload that takes a choice.
func networkOf(choice *string) *string {
	if choice == nil || *choice == ProjectVPC {
		return nil
	}
	return choice
}

// ApplyPendingVPC is the app as its next deployment makes it.
func (a App) ApplyPendingVPC() App {
	if a.PendingVPC != nil {
		a.VPC = networkOf(a.PendingVPC)
	}
	return a
}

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

// VPCs lists the named networks of the organisation's apps and databases, by name.
func (s *Store) VPCs(ctx context.Context) ([]string, error) {
	org, limit := ownerOrg(ctx), limitFrom(ctx)
	args := []any{org, org, limit, limit}
	rows, err := s.db.QueryContext(ctx, `SELECT vpc FROM apps JOIN projects p ON p.id=apps.project_id WHERE `+projectScope+` AND vpc<>''
 UNION SELECT pending_vpc AS vpc FROM apps JOIN projects p ON p.id=apps.project_id WHERE `+projectScope+` AND pending_vpc NOT IN ('','@project')
 UNION SELECT vpc FROM db_instances JOIN projects p ON p.id=db_instances.project_id WHERE `+projectScope+` AND vpc<>'' ORDER BY vpc`,
		slices.Concat(args, args, args)...)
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

// VPCHidden reports whether apps or databases are on the named network and none of them is
// in a project ctx is limited to: joining it would reach what the member cannot see.
func (s *Store) VPCHidden(ctx context.Context, name string) (bool, error) {
	if !ProjectLimited(ctx) {
		return false, nil
	}
	visible, err := s.VPCs(ctx)
	if err != nil || slices.Contains(visible, name) {
		return false, err
	}
	all, err := s.VPCs(WithOrg(ctx, ownerOrg(ctx)))
	return slices.Contains(all, name), err
}

// VolumeHidden reports whether an app of a project ctx is not limited to mounts the named
// volume.
func (s *Store) VolumeHidden(ctx context.Context, volume string) (bool, error) {
	limit := limitFrom(ctx)
	if limit == "" {
		return false, nil
	}
	var hidden bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM apps a, json_each(a.mounts) m
		WHERE json_extract(m.value, '$.type') = 'volume' AND json_extract(m.value, '$.source') = ?
		AND a.project_id NOT IN (SELECT value FROM json_each(?)))`, volume, limit).Scan(&hidden)
	return hidden, err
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
// A nil target cancels a pending change. An empty string means isolation, ProjectVPC the
// network of the project, which must be private.
func (s *Store) StageAppVPC(ctx context.Context, a App, target *string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE apps SET
 vpc=CASE WHEN current_deployment_id IS NULL AND ?1 IS NOT NULL THEN NULLIF(?1,'@project') ELSE vpc END,
 pending_vpc=CASE WHEN current_deployment_id IS NOT NULL AND NULLIF(?1,'@project') IS NOT vpc THEN ?1 END, updated_at=?2
 WHERE id=?3 AND vpc IS ?4 AND pending_vpc IS ?5
 AND NOT EXISTS(SELECT 1 FROM deployments WHERE app_id=?3 AND status IN ('queued','running'))
 AND EXISTS(SELECT 1 FROM projects WHERE id=apps.project_id AND network_phase='' AND (?1 IS NOT '@project' OR private_network=1))`, target, now(), a.ID, a.VPC, a.PendingVPC)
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
	from, to := a.VPC, networkOf(a.PendingVPC)
	var pending *string
	if reverse {
		from, to, pending = to, from, a.PendingVPC
	}
	return affected(s.db.ExecContext(ctx, `UPDATE apps SET current_deployment_id=NULLIF(?,''),desired_state=?,vpc=?,pending_vpc=?,updated_at=? WHERE id=? AND vpc IS ?`, dep, state, to, pending, now(), a.ID, from))
}

// SetStoppedDBPlacement saves the network and the runtime of a stopped database. A nil vpc
// that replaces another is the network of its project, which must be private.
func (s *Store) SetStoppedDBPlacement(ctx context.Context, d DBInstance, vpc *string, swarm bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := placementNameFree(ctx, tx, d, vpc); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE db_instances SET vpc=?1,swarm_service=?2,require_volume=1,updated_at=?3
 WHERE id=?4 AND project_id=?5 AND status='stopped' AND desired_state='stopped' AND (shared=0 OR ?2=0)
 AND vpc IS ?6 AND swarm_service=?7 AND NOT EXISTS(SELECT 1 FROM db_operations WHERE instance_id=?4 AND status IN ('queued','running'))
 AND EXISTS(SELECT 1 FROM projects WHERE id=db_instances.project_id AND network_phase='' AND (?1 IS NOT NULL OR ?6 IS NULL OR private_network=1))`, vpc, swarm, now(), d.ID, d.ProjectID, d.VPC, d.SwarmService)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrConflict
	}
	return tx.Commit()
}
