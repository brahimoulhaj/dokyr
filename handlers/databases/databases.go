package databases

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"go.laravel.com/event"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/events"
	"app/internal/auth"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/teams"
)

type StoreInput struct {
	Name         string `json:"name"`
	Engine       string `json:"engine"`
	Version      string `json:"version"`
	ProjectID    string `json:"project_id"`
	DatabaseName string `json:"database_name"`
	Username     string `json:"username"`
}

func (f *StoreInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(64)),
		rule.Field(&f.Engine, rule.Required, rule.In("postgres", "mariadb")),
		rule.Field(&f.ProjectID, rule.Required),
	)
}

type ShowQuery struct {
	Tab string `json:"tab"`
}

func Index(r *web.Request) *web.Response {
	st := services.Store(r)
	dbs, err := st.ListDBInstances(r)
	if err != nil {
		return web.Fail(err)
	}
	projs, err := st.ListProjects(r)
	if err != nil {
		return web.Fail(err)
	}
	projects := make([]inertia.Props, len(projs))
	for i, p := range projs {
		projects[i] = inertia.Props{"id": p.ID, "name": p.Name}
	}

	return inertia.Render("databases/Index", inertia.Props{
		"databases": dbs,
		"projects":  projects,
	})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StoreInput]()
	if err != nil {
		return web.Fail(err)
	}

	version := strings.TrimSpace(form.Version)
	if version == "" {
		if form.Engine == "postgres" {
			version = "17"
		} else {
			version = "11.4"
		}
	}
	dbName := strings.TrimSpace(form.DatabaseName)
	if dbName == "" {
		dbName = "app"
	}
	username := strings.TrimSpace(form.Username)
	if username == "" {
		username = "app"
	}

	st := services.Store(r)
	created, err := st.CreateDBInstance(r, store.DBInstance{
		ProjectID:    form.ProjectID,
		Name:         form.Name,
		Engine:       form.Engine,
		Version:      version,
		DatabaseName: dbName,
		Username:     username,
		DesiredState: "running",
		Status:       "creating",
	}, map[string]string{
		"password": auth.NewToken()[:24],
	})
	if errors.Is(err, store.ErrNotFound) {
		return web.Invalid("project_id", "project not found")
	}
	if errors.Is(err, store.ErrConflict) {
		return web.Invalid("name", "a database with this name already exists")
	}
	if err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	if err := st.AddEvent(r, store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     "database.create",
		TargetType: "database",
		TargetID:   created.ID,
		TargetName: created.Name,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "database.create", "error", err)
	}

	if team := teams.FromContext(r); team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{
			OrgID:    team.ID,
			Resource: "databases",
			ID:       created.ID,
		})
	}

	return web.Redirect("/databases/" + created.ID)
}

func Show(r *web.Request) *web.Response {
	id := r.PathValue("id")
	st := services.Store(r)

	db, err := st.GetDBInstance(r, id)
	if errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	q, err := r.Query[ShowQuery]()
	if err != nil {
		return web.Fail(err)
	}
	tab := "access"
	switch q.Tab {
	case "access", "backups", "logs", "settings":
		tab = q.Tab
	}

	names, err := st.DBInstanceDatabaseNames(r, db.ID)
	if err != nil {
		return web.Fail(err)
	}
	backups, err := st.ListDBBackups(r, db.ID)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("databases/Show", inertia.Props{
		"tab":            tab,
		"database":       db,
		"database_names": names,
		"backups":        backups,
	})
}

func Destroy(r *web.Request) *web.Response {
	id := r.PathValue("id")
	st := services.Store(r)

	db, err := st.GetDBInstance(r, id)
	if errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	if err := st.DeleteDBInstance(r, db.ID); err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	if err := st.AddEvent(r, store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     "database.delete",
		TargetType: "database",
		TargetID:   db.ID,
		TargetName: db.Name,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "database.delete", "error", err)
	}

	if team := teams.FromContext(r); team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{
			OrgID:    team.ID,
			Resource: "databases",
			ID:       db.ID,
		})
	}

	return web.RedirectRoute("databases.index")
}
