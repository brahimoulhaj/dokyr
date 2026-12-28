package store

import "context"

// appsWhere lists the apps a condition holds for, in every organisation.
func (s *Store) appsWhere(ctx context.Context, condition string, args ...any) ([]App, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+appCols+` FROM apps WHERE `+condition+` ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []App{}
	for rows.Next() {
		a, err := s.scanApp(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// PushDeployGitApps lists the Git apps that have deploy on push turned on.
func (s *Store) PushDeployGitApps(ctx context.Context) ([]App, error) {
	return s.appsWhere(ctx, `source_type = ? AND push_deploy = 1`, SourceGit)
}

// AppsToFollow lists the Git apps a new commit on their branch should deploy now: deploy on
// push is on, and the app runs, or was deployed and never succeeded (the push may be the
// fix). An app nobody deployed yet, or stopped, is left alone, and one with a deployment
// under way waits for its end.
func (s *Store) AppsToFollow(ctx context.Context) ([]App, error) {
	return s.appsWhere(ctx, `source_type = ? AND push_deploy = 1
		AND (desired_state = ? OR current_deployment_id IS NULL AND EXISTS (SELECT 1 FROM deployments d WHERE d.app_id = apps.id))
		AND NOT EXISTS (SELECT 1 FROM deployments d WHERE d.app_id = apps.id AND d.status IN (?, ?))`,
		SourceGit, StateRunning, DeployQueued, DeployRunning)
}

// NoteBranchCommit records commit as the newest one of the app's branch that was dealt with,
// unless the app moved on since a was read: another commit was recorded, or its repository or
// branch changed.
func (s *Store) NoteBranchCommit(ctx context.Context, a App, commit string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE apps SET branch_commit = ? WHERE id = ? AND git_repository = ? AND git_branch = ? AND branch_commit = ?`,
		commit, a.ID, a.Git.Repository, a.Git.Branch, a.BranchCommit)
	return err
}

// SetBuiltCommit records the commit a deployment of src fetched as the newest one of the
// app's branch, unless its repository or branch changed meanwhile.
func (s *Store) SetBuiltCommit(ctx context.Context, appID string, src GitSource, commit string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE apps SET branch_commit = ? WHERE id = ? AND git_repository = ? AND git_branch = ?`,
		commit, appID, src.Repository, src.Branch)
	return err
}
