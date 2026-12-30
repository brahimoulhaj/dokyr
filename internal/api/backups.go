package api

import (
	"net/http"

	"panel/internal/volumebackup"
)

// handleBackupOverview answers what the caller's organisation has to back up, database
// servers and app volumes, with the last result of each: what each one's own page shows,
// in one list. The panel's own backup is not in it (handleGetPanelBackup).
func (s *Server) handleBackupOverview(w http.ResponseWriter, r *http.Request) {
	databases, err := s.store.DatabaseBackupStates(r.Context())
	if err != nil {
		s.internal(w, "backups of databases", err)
		return
	}
	volumes, err := s.store.VolumeBackupStates(r.Context(), volumebackup.Volumes)
	if err != nil {
		s.internal(w, "backups of volumes", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"databases": databases, "volumes": volumes})
}
