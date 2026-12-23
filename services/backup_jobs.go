package services

import (
	"context"
	"errors"

	"app/internal/executor"
	"app/internal/id"
	"app/internal/selfbackup"
	"app/internal/store"
	"app/models"
)

type backupInput struct{ name, passphrase string }

// Keep the passphrase out of the database, including snapshots of the queue.
func (s Services) QueueBackupCheck(ctx context.Context, name, passphrase string, stage bool) (string, error) {
	if s.backupInputs == nil {
		return "", errors.New("backup worker unavailable")
	}
	j := store.PanelJob{Kind: "backup.inspect", Label: "Inspect panel backup", Resource: "panel-backup", Href: "/backups", UserID: models.CurrentUser(ctx).ID, Argument: id.New()}
	if stage {
		j.Kind, j.Label = "backup.restore", "Stage panel restore"
	}
	s.backupInputs.Store(j.Argument, backupInput{name, passphrase})
	jobID, err := Store(ctx).QueuePanelJob(ctx, j)
	if err != nil {
		s.backupInputs.Delete(j.Argument)
	}
	return jobID, err
}

func (s Services) checkBackup(ctx context.Context, st *store.Store, j store.PanelJob, email string, progress func(string)) error {
	raw, ok := s.backupInputs.LoadAndDelete(j.Argument)
	if !ok {
		return errors.New("backup request expired")
	}
	in := raw.(backupInput)
	var m selfbackup.Manifest
	var err error
	if j.Kind == "backup.restore" {
		progress("Checking archive and staging restore")
		m, err = s.PanelBackups.Restore(ctx, in.name, in.passphrase, email)
	} else {
		progress("Downloading and checking encrypted archive")
		m, err = s.PanelBackups.Inspect(ctx, in.name, in.passphrase)
	}
	if err != nil {
		return err
	}
	return st.SavePanelJobResult(ctx, j.ID, map[string]any{"name": in.name, "created_at": m.CreatedAt, "panel_version": m.PanelVersion, "schema_version": m.SchemaVersion, "restarting": false})
}

func (s Services) Orphans(st *store.Store) executor.Orphans {

	return executor.Orphans{Ex: s.Executor, Known: func(ctx context.Context, kind executor.Kind, id string) bool {
		ctx = store.WithOrg(ctx, "")
		var err error
		switch kind {
		case executor.KindApp:
			ok, err := st.AppExists(ctx, id)
			return ok || err != nil
		case executor.KindAgent:
			_, err = st.GetAgentInstance(ctx, id)
		default:
			_, err = st.GetDBInstance(ctx, id)
		}
		return !errors.Is(err, store.ErrNotFound)
	}}
}
