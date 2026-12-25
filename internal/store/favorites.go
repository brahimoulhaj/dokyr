package store

import "context"

// SetProjectFavorite adds the project to the user's favorites, or takes it out.
func (s *Store) SetProjectFavorite(ctx context.Context, userID, projectID string, favorite bool) error {
	query := `DELETE FROM project_favorites WHERE user_id = ? AND project_id = ?`
	if favorite {
		query = `INSERT OR IGNORE INTO project_favorites (user_id, project_id) VALUES (?, ?)`
	}
	_, err := s.db.ExecContext(ctx, query, userID, projectID)
	return err
}

// ProjectFavorites returns the IDs of the user's favorite projects.
func (s *Store) ProjectFavorites(ctx context.Context, userID string) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT project_id FROM project_favorites WHERE user_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}
