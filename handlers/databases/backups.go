package databases

import (
	"net/http"

	"go.laravel.com/web"

	"app/internal/store"
	"app/models"
	"app/services"
)

type restoreInput struct {
	Name     string  `json:"name"`
	VPC      *string `json:"vpc"`
	WorkerID string  `json:"worker_id"`
}

func RestoreBackup(r *web.Request) *web.Response {
	db, fail := loadDatabase(r)
	if fail != nil {
		return fail
	}
	svc := services.From(r).Databases
	if svc == nil {
		return unavailable()
	}
	in, err := r.Bind[restoreInput]()
	if err != nil {
		return web.Fail(err)
	}
	backupID := r.PathValue("backup")
	backup, err := services.Store(r).GetDBBackup(r, db.ID, backupID)
	if err != nil {
		return databaseInputError(err)
	}
	if backup.InstanceID != db.ID {
		return web.Abort(http.StatusNotFound)
	}
	if backup.Scope == "instance" {
		if invalid := invalidPlacement(r, in.VPC, in.WorkerID); invalid != nil {
			return invalid
		}
		created, _, err := svc.RestoreInstance(r, db.ID, backupID, store.DBInstance{
			VPC: in.VPC, WorkerID: in.WorkerID,
			ProjectID: db.ProjectID, Name: in.Name, CPULimit: db.CPULimit, MemoryMB: db.MemoryMB,
		})
		if err != nil {
			return databaseInputError(err)
		}
		notifyDatabase(r, "database.restore_instance", created, "")
		return web.Redirect("/databases/" + created.ID + "?tab=logs")
	}
	if _, err := svc.BackupAction(r, db.ID, "restore", map[string]string{"backup_id": backupID, "name": in.Name}); err != nil {
		return databaseInputError(err)
	}
	notifyDatabase(r, "database.restore", db, "")
	return web.Redirect("/databases/" + db.ID + "?tab=backups")
}

func DestroyBackup(r *web.Request) *web.Response {
	db, fail := loadDatabase(r)
	if fail != nil {
		return fail
	}
	svc := services.From(r).Databases
	if svc == nil {
		return unavailable()
	}
	if _, err := services.Store(r).QueuePanelJob(r, store.PanelJob{UserID: models.CurrentUser(r).ID, Kind: "database.delete_backup", Resource: db.ID, Argument: r.PathValue("backup"), Label: "Delete backup · " + db.Name, Href: "/databases/" + db.ID + "?tab=backups"}); err != nil {
		return databaseInputError(err)
	}
	return web.Redirect("/databases/" + db.ID + "?tab=backups")
}

type deletedRestoreInput struct {
	Name      string  `json:"name"`
	ProjectID string  `json:"project_id"`
	TargetID  string  `json:"target_id"`
	VPC       *string `json:"vpc"`
}

func RestoreDeletedBackup(r *web.Request) *web.Response {
	backup, fail := loadDeletedBackup(r)
	if fail != nil {
		return fail
	}
	svc := services.From(r).Databases
	if svc == nil {
		return unavailable()
	}
	in, err := r.Bind[deletedRestoreInput]()
	if err != nil {
		return web.Fail(err)
	}
	st := services.Store(r)
	if backup.Scope == "instance" {
		if err := st.InOrg(r, store.KindProject, in.ProjectID); err != nil {
			return databaseInputError(err)
		}
		if invalid := invalidPlacement(r, in.VPC, ""); invalid != nil {
			return invalid
		}
		db, _, err := svc.RestoreInstance(r, backup.InstanceID, backup.ID, store.DBInstance{
			VPC:       in.VPC,
			ProjectID: in.ProjectID, Name: in.Name, CPULimit: 1, MemoryMB: 512,
		})
		if err != nil {
			return databaseInputError(err)
		}
		notifyDatabase(r, "database.restore_instance", db, backup.ID)
		return web.Redirect("/databases/" + db.ID + "?tab=logs")
	}

	if err := st.InOrg(r, store.KindDatabase, in.TargetID); err != nil {
		return databaseInputError(err)
	}
	if _, err := svc.BackupAction(r, in.TargetID, "restore", map[string]string{
		"backup_id": backup.ID, "name": in.Name, "source_id": backup.InstanceID,
	}); err != nil {
		return databaseInputError(err)
	}
	return web.Redirect("/databases/" + in.TargetID + "?tab=backups")
}

func DestroyDeletedBackup(r *web.Request) *web.Response {
	backup, fail := loadDeletedBackup(r)
	if fail != nil {
		return fail
	}
	svc := services.From(r).Databases
	if svc == nil {
		return unavailable()
	}
	if _, err := services.Store(r).QueuePanelJob(r, store.PanelJob{UserID: models.CurrentUser(r).ID, Kind: "database.delete_archive", Resource: backup.ID, Label: "Delete archived backup · " + backup.InstanceName, Href: "/backups"}); err != nil {
		return databaseInputError(err)
	}
	return web.Redirect("/databases")
}

func loadDeletedBackup(r *web.Request) (store.OrphanDBBackup, *web.Response) {
	st := services.Store(r)
	backup, err := st.GetOrphanDBBackup(r, r.PathValue("backup"))
	if err != nil {
		return backup, databaseInputError(err)
	}
	if err := st.InOrg(r, store.KindS3Connection, backup.S3ConnectionID); err != nil {
		return backup, databaseInputError(err)
	}
	return backup, nil
}
