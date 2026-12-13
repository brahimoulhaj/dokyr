package databases

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"go.laravel.com/web"

	"app/internal/store"
	"app/models"
	"app/services"
	"app/teams"
)

func loadDatabase(r *web.Request) (store.DBInstance, *web.Response) {
	st := services.Store(r)
	id := r.PathValue("id")
	if err := st.InOrg(r, store.KindDatabase, id); errors.Is(err, store.ErrNotFound) {
		return store.DBInstance{}, web.Abort(http.StatusNotFound)
	} else if err != nil {
		return store.DBInstance{}, web.Fail(err)
	}
	db, err := st.GetDBInstance(r, id)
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

	destination := "/databases/" + db.ID
	query, err := r.Query[ShowQuery]()
	if err != nil {
		return web.Fail(err)
	}
	switch query.Tab {
	case "overview", "access", "connection", "backups", "logs", "metrics", "settings":
		destination += "?tab=" + query.Tab
	}
	if svc := services.From(r); svc != nil && svc.Databases != nil {
		if _, err := svc.Databases.Enqueue(r, db.ID, action); err != nil {
			return web.Redirect(destination).With("status", "db-error: "+databaseMessage(err))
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
	return web.Redirect(destination)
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

	if err := services.Store(r).InOrg(r, store.KindS3Connection, in.S3ConnectionID); err != nil {
		return databaseInputError(err)
	}
	if svc := services.From(r); svc != nil && svc.Databases != nil {
		dbName := strings.TrimSpace(in.DatabaseName)
		scope := "database"
		if dbName == "" {
			scope = "instance"
		}
		if _, err := svc.Databases.BackupAction(r, db.ID, "backup", map[string]string{
			"s3_connection_id": in.S3ConnectionID,
			"database":         dbName,
			"scope":            scope,
		}); err != nil {
			return web.Redirect("/databases/"+db.ID+"?tab=backups").With("status", "db-error: "+databaseMessage(err))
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
		if _, err := services.Store(r).QueuePanelJob(r, store.PanelJob{UserID: models.CurrentUser(r).ID, Kind: "database.public_access", Resource: db.ID, Argument: strconv.Itoa(in.Port) + ":" + strings.TrimSpace(in.Allow), Label: "Update public access · " + db.Name, Href: "/databases/" + db.ID + "?tab=settings"}); err != nil {
			return web.Redirect("/databases/"+db.ID+"?tab=settings").With("status", "db-error: "+databaseMessage(err))
		}
		return web.Redirect("/databases/" + db.ID + "?tab=settings")
	} else {
		if err := services.Store(r).SetDBInstancePublic(r, db.ID, in.Port, strings.TrimSpace(in.Allow)); err != nil {
			return web.Fail(err)
		}
	}

	notifyDatabase(r, "database.public_access", db, "")
	return web.Redirect("/databases/"+db.ID+"?tab=settings").With("status", "db-public-updated")
}
