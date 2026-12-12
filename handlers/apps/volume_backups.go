package apps

import (
	"errors"
	"log/slog"
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/internal/store"
	"app/internal/volumebackup"
	"app/models"
	"app/services"
	"app/teams"
)

func volumeBackupProps(r *web.Request, st *store.Store, app store.App, props inertia.Props) error {
	backups, err := st.AppVolumeBackups(r, app.ID)
	if err != nil {
		return err
	}
	rows := make([]inertia.Props, 0, len(backups))
	for _, b := range backups {
		rows = append(rows, inertia.Props{"id": b.ID, "volume": b.Volume, "size": b.Size, "status": b.Status, "error": b.Error, "created_at": b.CreatedAt})
	}
	connections, err := st.ListS3Connections(r)
	if err != nil {
		return err
	}
	storage := make([]inertia.Props, 0, len(connections))
	for _, c := range connections {
		storage = append(storage, inertia.Props{"id": c.ID, "name": c.Name})
	}
	vols := volumebackup.Volumes(app)
	if vols == nil {
		vols = []string{}
	}
	props["volume_backups"] = inertia.Props{"volumes": vols, "backups": rows, "storage": storage}
	return nil
}

func StartVolumeBackup(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	runtime := services.From(r).VolumeBackups
	if runtime == nil {
		return web.Invalid("backup", "volume backups are not available")
	}
	in, err := r.Bind[struct {
		Volume    string `json:"volume"`
		StorageID string `json:"s3_connection_id"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	if team := teams.FromContext(r); team != nil && team.Role == models.Maintainer && store.ReservedVolumeName(in.Volume) {
		return web.Abort(http.StatusForbidden)
	}
	st := services.Store(r)
	if err := st.InOrg(r, store.KindS3Connection, in.StorageID); errors.Is(err, store.ErrNotFound) {
		return web.Invalid("s3_connection_id", "s3_connection_id must be an existing storage connection")
	} else if err != nil {
		return web.Fail(err)
	}
	_, err = runtime.Start(r, app, in.Volume, in.StorageID, models.CurrentUser(r).Email)
	if err != nil {
		return volumeBackupError(r, err)
	}
	return settingsRedirect(r, app)
}

func RestoreVolumeBackup(r *web.Request) *web.Response {
	return changeVolumeBackup(r, true)
}

func DeleteVolumeBackup(r *web.Request) *web.Response {
	return changeVolumeBackup(r, false)
}

func changeVolumeBackup(r *web.Request, restore bool) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	team := teams.FromContext(r)
	if team == nil || team.Role == models.Maintainer {
		return web.Abort(http.StatusForbidden)
	}
	st := services.Store(r)
	backup, err := st.GetVolumeBackup(r, r.PathValue("backup"))
	if errors.Is(err, store.ErrNotFound) || err == nil && backup.AppID != app.ID {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}
	runtime := services.From(r).VolumeBackups
	if runtime == nil {
		return web.Invalid("backup", "volume backups are not available")
	}
	if restore {
		_, err = runtime.Restore(r, backup.ID, models.CurrentUser(r).Email)
	} else {
		_, err = st.QueuePanelJob(r, store.PanelJob{UserID: models.CurrentUser(r).ID, Kind: "volume.backup_delete", Resource: backup.ID, Label: "Delete volume backup · " + app.Name, Href: appURL(app) + "?tab=settings"})
	}
	if err != nil {
		return volumeBackupError(r, err)
	}
	return settingsRedirect(r, app)
}

func volumeBackupError(r *web.Request, err error) *web.Response {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return web.Abort(http.StatusNotFound)
	case errors.Is(err, volumebackup.ErrNotVolume), errors.Is(err, volumebackup.ErrBusy), errors.Is(err, volumebackup.ErrRunning),
		errors.Is(err, volumebackup.ErrNotReady), errors.Is(err, volumebackup.ErrAppGone):
		return web.Invalid("backup", err.Error())
	default:
		slog.ErrorContext(r, "volume backup", "error", err)
		return web.Invalid("backup", "the storage or the container host could not be reached")
	}
}
