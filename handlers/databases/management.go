package databases

import (
	"errors"
	"log/slog"
	"net/http"

	"go.laravel.com/web"

	"app/internal/database"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/teams"
)

type catalogInput struct {
	Name       string `json:"name"`
	DatabaseID string `json:"database_id"`
	UserID     string `json:"user_id"`
	Access     string `json:"access"`
}

func ManageCatalog(r *web.Request) *web.Response {
	db, fail := loadDatabase(r)
	if fail != nil {
		return fail
	}
	action := r.PathValue("action")
	if action == "database_delete" || action == "user_delete" {
		team := teams.FromContext(r)
		if team == nil || (team.Role != models.Owner && team.Role != models.Admin) {
			return web.Abort(http.StatusForbidden)
		}
	}
	in, err := r.Bind[catalogInput]()
	if err != nil {
		return web.Fail(err)
	}
	svc := services.From(r).Databases
	if svc == nil {
		return unavailable()
	}
	_, err = svc.Manage(r, db.ID, action, map[string]string{
		"name": in.Name, "database_id": in.DatabaseID, "user_id": in.UserID, "access": in.Access,
	})
	if errors.Is(err, store.ErrConflict) {
		return web.Invalid("operation", "A database or user with this name already exists in this instance")
	}
	if err != nil {
		return databaseInputError(err)
	}
	notifyDatabase(r, "database."+action, db, "")
	return web.Redirect("/databases/" + db.ID + "?tab=access")
}

func SaveBackupPolicy(r *web.Request) *web.Response {
	db, fail := loadDatabase(r)
	if fail != nil {
		return fail
	}
	in, err := r.Bind[store.BackupPolicy]()
	if err != nil {
		return web.Fail(err)
	}
	svc := services.From(r).Databases
	if svc == nil {
		return unavailable()
	}
	if err := services.Store(r).InOrg(r, store.KindS3Connection, in.S3ConnectionID); err != nil {
		return databaseInputError(err)
	}
	in.ID, in.InstanceID = "", db.ID
	if _, err := svc.SaveBackupPolicy(r, in); err != nil {
		return databaseInputError(err)
	}
	return web.Redirect("/databases/" + db.ID + "?tab=backups")
}

const databaseFailedMessage = "the database operation failed; check Docker and try again"

func unavailable() *web.Response {
	return web.Abortf(http.StatusServiceUnavailable, "database management is unavailable")
}

func databaseInputError(err error) *web.Response {
	switch {
	case errors.Is(err, database.ErrInvalid), errors.Is(err, database.ErrBusy), errors.Is(err, store.ErrDBNetworkMove):
		return web.Invalid("operation", err.Error())
	case errors.Is(err, store.ErrConflict):
		return web.Invalid("operation", "a database instance with this name already exists in the project")
	case errors.Is(err, store.ErrNotFound):
		return web.Abort(http.StatusNotFound)
	default:
		slog.Error("database operation", "error", err)
		return web.Abortf(http.StatusBadGateway, databaseFailedMessage)
	}
}

// databaseMessage is the text safe to flash: service errors can carry raw Docker diagnostics.
func databaseMessage(err error) string {
	if errors.Is(err, database.ErrInvalid) || errors.Is(err, database.ErrBusy) {
		return err.Error()
	}
	slog.Error("database operation", "error", err)
	return databaseFailedMessage
}
