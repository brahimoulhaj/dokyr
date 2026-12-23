package databases

import (
	"context"
	"errors"
	"net/http"
	"time"

	"go.laravel.com/web"

	"app/internal/database"
	"app/internal/executor"
	"app/internal/store"
	"app/services"
)

func Logs(r *web.Request) *web.Response {
	db, fail := loadDatabase(r)
	if fail != nil {
		return fail
	}
	svc := services.From(r).Databases
	if svc == nil {
		return web.Abortf(http.StatusServiceUnavailable, "Database logs are unavailable.")
	}
	if r.Header.Get("Accept") == "text/event-stream" {
		return (web.EventStream{KeepAlive: 15 * time.Second, WithoutEndEvent: true, Stream: func(send func(web.Event) error) error {
			ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
			defer cancel()
			err := svc.FollowLogs(ctx, db.ID, func(line executor.LogLine) {
				if send(web.Event{Name: "log", Data: line}) != nil {
					cancel()
				}
			})
			if err != nil && ctx.Err() == nil {
				return send(web.Event{Name: "stopped", Data: "closed"})
			}
			return nil
		}}).Response()
	}
	ctx, cancel := context.WithTimeout(r, 10*time.Second)
	defer cancel()
	provision, err := svc.ProvisionLogs(db.ID)
	if err != nil {
		return web.Fail(err)
	}
	runtime, err := svc.Logs(ctx, db.ID)
	return web.JSON(map[string]any{
		"provision": provision, "runtime": runtime,
		"runtime_unavailable": err != nil && !errors.Is(err, executor.ErrNotFound),
	}).WithHeader("Cache-Control", "no-store")
}

func Connection(r *web.Request) *web.Response {
	db, fail := loadDatabase(r)
	if fail != nil {
		return fail
	}
	creds, err := services.Store(r).DBInstanceCredentials(r, db.ID)
	if err != nil {
		return web.Fail(err)
	}
	notifyDatabase(r, "database.credentials", db, "")
	return web.JSON(database.Connection(db, creds)).WithHeader("Cache-Control", "no-store")
}

type projectInput struct {
	ProjectID string `json:"project_id"`
}

func Update(r *web.Request) *web.Response {
	db, fail := loadDatabase(r)
	if fail != nil {
		return fail
	}
	in, err := r.Bind[projectInput]()
	if err != nil {
		return web.Fail(err)
	}
	if err := services.Store(r).InOrg(r, store.KindProject, in.ProjectID); errors.Is(err, store.ErrNotFound) {
		return web.Invalid("project_id", "project not found")
	} else if err != nil {
		return web.Fail(err)
	}

	svc := services.From(r).Databases
	if svc == nil {
		return unavailable()
	}
	if _, err := svc.MoveProject(r, db.ID, in.ProjectID); err != nil {
		if errors.Is(err, database.ErrInvalid) || errors.Is(err, database.ErrBusy) || errors.Is(err, store.ErrDBNetworkMove) {
			return web.Invalid("project_id", err.Error())
		}
		return databaseInputError(err)
	}
	notifyDatabase(r, "database.project.update", db, "")
	return web.Redirect("/databases/"+db.ID+"?tab=settings").With("status", "db-project-updated")
}

func UserConnection(r *web.Request) *web.Response {
	db, fail := loadDatabase(r)
	if fail != nil {
		return fail
	}
	st := services.Store(r)
	catalog, err := st.DatabaseCatalog(r, db.ID)
	if err != nil {
		return web.Fail(err)
	}
	var user store.DatabaseUser
	var name string
	for _, u := range catalog.Users {
		if u.ID == r.PathValue("user") {
			user = u
			break
		}
	}
	for _, d := range catalog.Databases {
		if d.ID == r.URL.Query().Get("database_id") {
			name = d.Name
			break
		}
	}
	if user.ID == "" || name == "" {
		return web.Abortf(http.StatusNotFound, "database or user not found in this instance")
	}
	if user.External {
		return web.Abortf(http.StatusConflict, "This user was created outside the panel, which does not know its password. Rotate the password to get its connection details")
	}
	password, err := st.DatabaseUserPassword(r, db.ID, user.Name)
	if err != nil {
		return web.Fail(err)
	}
	db.Username, db.DatabaseName = user.Name, name
	notifyDatabase(r, "database.credentials", db, user.Name+" → "+name)
	return web.JSON(database.Connection(db, map[string]string{"password": password})).WithHeader("Cache-Control", "no-store")
}

func PublicAccess(r *web.Request) *web.Response {
	db, fail := loadDatabase(r)
	if fail != nil {
		return fail
	}
	svc := services.From(r).Databases
	if svc == nil {
		return unavailable()
	}
	info, err := svc.PublicAccess(r, db.ID)
	if err != nil {
		return databaseInputError(err)
	}
	return web.JSON(info).WithHeader("Cache-Control", "no-store")
}

func Certificate(r *web.Request) *web.Response {
	db, fail := loadDatabase(r)
	if fail != nil {
		return fail
	}
	svc := services.From(r).Databases
	if svc == nil {
		return unavailable()
	}
	pem, err := svc.Certificate(r, db.ID)
	if err != nil {
		return databaseInputError(err)
	}
	return web.Text(pem).
		WithHeader("Content-Type", "application/x-pem-file").
		WithHeader("Content-Disposition", `attachment; filename="`+db.Name+`-ca.pem"`)
}
