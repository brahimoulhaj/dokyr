package mcpapi

import (
	"app/internal/selfbackup"
	"app/internal/store"
	"context"
	"errors"
	"io"
	"net/http"
	"time"
)

// PanelBackups backs up the panel's own database and key.
type PanelBackups interface {
	Run(ctx context.Context, actor string) (selfbackup.Object, error)
	List(ctx context.Context) ([]selfbackup.Object, error)
	Download(ctx context.Context, name string) (io.ReadCloser, error)
	NextRun(ctx context.Context) *time.Time
	Running() bool
	// Inspect decrypts and checks a backup in storage without keeping anything.
	Inspect(ctx context.Context, name, passphrase string) (selfbackup.Manifest, error)
	// Restore stages a backup to replace the database and key at the next start.
	Restore(ctx context.Context, name, passphrase, actor string) (selfbackup.Manifest, error)
}

func (s *Server) SetPanelBackups(b PanelBackups) { s.panelBackups = b }

type panelBackupJSON struct {
	Enabled        bool                    `json:"enabled"`
	S3ConnectionID string                  `json:"s3_connection_id"`
	Schedule       string                  `json:"schedule"`
	Keep           int                     `json:"keep"`
	HasPassphrase  bool                    `json:"has_passphrase"`
	Configured     bool                    `json:"configured"`
	NextRunAt      *time.Time              `json:"next_run_at"`
	Status         store.PanelBackupStatus `json:"status"`
	Running        bool                    `json:"running"`
}

func (s *Server) requirePanelBackups(w http.ResponseWriter) bool {
	if s.panelBackups == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "panel backups are not available")
		return false
	}
	return true
}

func (s *Server) handleGetPanelBackup(w http.ResponseWriter, r *http.Request) {
	if !s.requirePanelBackups(w) {
		return
	}
	ctx := r.Context()
	out := panelBackupJSON{Schedule: "0 3 * * *", Keep: 14}
	cfg, err := s.store.GetPanelBackupConfig(ctx)
	switch {
	case err == nil:
		out.Configured = true
		out.Enabled, out.S3ConnectionID, out.Schedule, out.Keep = cfg.Enabled, cfg.S3ConnectionID, cfg.Schedule, cfg.Keep
		out.HasPassphrase = cfg.Passphrase != ""
	case !errors.Is(err, store.ErrNoBackupConfig):
		s.internal(w, "panel backup settings", err)
		return
	}
	if out.Status, err = s.store.GetPanelBackupStatus(ctx); err != nil {
		s.internal(w, "panel backup status", err)
		return
	}
	out.NextRunAt = s.panelBackups.NextRun(ctx)
	out.Running = s.panelBackups.Running()
	writeJSON(w, http.StatusOK, out)
}

// handleRunPanelBackup starts a backup and answers at once; the change stream and the
// status say when it is done.
func (s *Server) handleRunPanelBackup(w http.ResponseWriter, r *http.Request) {
	if !s.requirePanelBackups(w) {
		return
	}
	if s.panelBackups.Running() {
		writeError(w, http.StatusConflict, "busy", selfbackup.ErrBusy.Error())
		return
	}
	actor := userFrom(r.Context()).Email
	go func() {
		// Outlives the request; a backup that never finishes gives up after an hour.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), time.Hour)
		defer cancel()
		_, _ = s.panelBackups.Run(ctx, actor) // outcome lands in the status and the activity log
	}()
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) handleListPanelBackups(w http.ResponseWriter, r *http.Request) {
	if !s.requirePanelBackups(w) {
		return
	}
	list, err := s.panelBackups.List(r.Context())
	if err != nil {
		s.log.Warn("list panel backups", "error", err)
		writeError(w, http.StatusBadGateway, "storage_error", "the backups could not be listed from storage: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}
