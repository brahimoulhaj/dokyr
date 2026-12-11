package databases

import (
	"errors"
	"net/http"
	"strings"

	"go.laravel.com/web"

	"app/internal/store"
	"app/models"
	"app/services"
	"app/teams"
)

func loadDatabase(r *web.Request) (store.DBInstance, *web.Response) {
	db, err := services.Store(r).GetDBInstance(r, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		return store.DBInstance{}, web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return store.DBInstance{}, web.Fail(err)
	}
	return db, nil
}

func Start(r *web.Request) *web.Response   { return runAction(r, "start") }
func Stop(r *web.Request) *web.Response    { return runAction(r, "stop") }
func Restart(r *web.Request) *web.Response { return runAction(r, "restart") }

func runAction(r *web.Request, action string) *web.Response {
	db, fail := loadDatabase(r)
	if fail != nil {
		return fail
	}

	if svc := services.From(r); svc != nil && svc.Databases != nil {
		if _, err := svc.Databases.Enqueue(r, db.ID, action); err != nil {
			return web.Redirect("/databases/"+db.ID).With("status", "db-error: "+err.Error())
		}
	} else {
		desired := "running"
		status := "running"
		if action == "stop" {
			desired = "stopped"
			status = "stopped"
		}
		if err := services.Store(r).SetDBInstanceState(r, db.ID, desired, status, ""); err != nil {
			return web.Fail(err)
		}
	}

	notifyDatabase(r, "database."+action, db, "")
	return web.Redirect("/databases/" + db.ID)
}

type backupInput struct {
	S3ConnectionID string `json:"s3_connection_id"`
	DatabaseName   string `json:"database_name"`
}

func RunBackup(r *web.Request) *web.Response {
	db, fail := loadDatabase(r)
	if fail != nil {
		return fail
	}
	in, err := r.Bind[backupInput]()
	if err != nil {
		return web.Fail(err)
	}
	if strings.TrimSpace(in.S3ConnectionID) == "" {
		return web.Invalid("s3_connection_id", "choose an S3 backup destination")
	}

	if svc := services.From(r); svc != nil && svc.Databases != nil {
		dbName := strings.TrimSpace(in.DatabaseName)
		if dbName == "" {
			dbName = db.DatabaseName
		}
		if _, err := svc.Databases.BackupAction(r, db.ID, "backup", map[string]string{
			"s3_connection_id": in.S3ConnectionID,
			"database_name":    dbName,
		}); err != nil {
			return web.Redirect("/databases/"+db.ID+"?tab=backups").With("status", "db-error: "+err.Error())
		}
	}

	notifyDatabase(r, "database.backup", db, "")
	return web.Redirect("/databases/" + db.ID + "?tab=backups")
}

type publicInput struct {
	Port  int    `json:"port"`
	Allow string `json:"allow"`
}

func UpdatePublicAccess(r *web.Request) *web.Response {
	team := teams.FromContext(r)
	if team == nil || (team.Role != models.Owner && team.Role != models.Admin) {
		return web.Abort(http.StatusForbidden)
	}

	db, fail := loadDatabase(r)
	if fail != nil {
		return fail
	}
	in, err := r.Bind[publicInput]()
	if err != nil {
		return web.Fail(err)
	}

	if svc := services.From(r); svc != nil && svc.Databases != nil {
		if _, err := svc.Databases.SetPublicAccess(r, db.ID, in.Port, strings.TrimSpace(in.Allow)); err != nil {
			return web.Redirect("/databases/"+db.ID+"?tab=settings").With("status", "db-error: "+err.Error())
		}
	} else {
		if err := services.Store(r).SetDBInstancePublic(r, db.ID, in.Port, strings.TrimSpace(in.Allow)); err != nil {
			return web.Fail(err)
		}
	}

	notifyDatabase(r, "database.public_access", db, "")
	return web.Redirect("/databases/"+db.ID+"?tab=settings").With("status", "db-public-updated")
}
