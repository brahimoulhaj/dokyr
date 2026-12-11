package databases

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"go.laravel.com/event"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/events"
	"app/internal/auth"
	"app/internal/database"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/teams"
)

type StoreInput struct {
	Name         string  `json:"name"`
	Engine       string  `json:"engine"`
	Version      string  `json:"version"`
	ProjectID    string  `json:"project_id"`
	DatabaseName string  `json:"database_name"`
	Username     string  `json:"username"`
	CPULimit     float64 `json:"cpu_limit"`
	MemoryMB     int64   `json:"memory_mb"`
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
		"engines":   database.Engines(),
	})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StoreInput]()
	if err != nil {
		return web.Fail(err)
	}

	version := strings.TrimSpace(form.Version)
	if version == "" {
		for _, eng := range database.Engines() {
			if eng.ID == form.Engine && len(eng.Versions) > 0 {
				version = eng.Versions[0]
				break
			}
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

	spec := store.DBInstance{
		ProjectID:    form.ProjectID,
		Name:         strings.TrimSpace(form.Name),
		Engine:       form.Engine,
		Version:      version,
		DatabaseName: dbName,
		Username:     username,
		CPULimit:     form.CPULimit,
		MemoryMB:     form.MemoryMB,
		DesiredState: "running",
		Status:       "provisioning",
	}

	var created store.DBInstance
	if svc := services.From(r); svc != nil && svc.Databases != nil {
		created, _, err = svc.Databases.CreateWithOperation(r, spec)
	} else {
		created, err = services.Store(r).CreateDBInstance(r, spec, map[string]string{
			"password": auth.NewToken()[:24],
		})
	}
	if errors.Is(err, store.ErrNotFound) {
		return web.Invalid("project_id", "project not found")
	}
	if errors.Is(err, store.ErrConflict) {
		return web.Invalid("name", "a database with this name already exists")
	}
	if err != nil {
		return web.Fail(err)
	}

	notifyDatabase(r, "database.create", created, created.Engine+" "+created.Version)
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
	tab := "overview"
	switch q.Tab {
	case "overview", "access", "connection", "backups", "logs", "metrics", "settings":
		tab = q.Tab
	}

	projectName := db.ProjectID
	if proj, perr := st.GetProject(r, db.ProjectID); perr == nil {
		projectName = proj.Name
	}

	names, err := st.DBInstanceDatabaseNames(r, db.ID)
	if err != nil {
		return web.Fail(err)
	}
	backups, err := st.ListDBBackups(r, db.ID)
	if err != nil {
		return web.Fail(err)
	}
	s3Conns, err := st.ListS3Connections(r)
	if err != nil {
		return web.Fail(err)
	}

	creds, _ := st.DBInstanceCredentials(r, db.ID)
	password := creds["password"]
	host := database.ContainerName(db.ID)
	port := 5432
	scheme := "postgres"
	if db.Engine == "mariadb" {
		port = 3306
		scheme = "mysql"
	}
	uri := fmt.Sprintf("%s://%s:%s@%s:%d/%s",
		scheme,
		url.QueryEscape(db.Username),
		url.QueryEscape(password),
		host,
		port,
		url.PathEscape(db.DatabaseName),
	)

	runtimeState := ""
	logs := []string{}
	if svc := services.From(r); svc != nil && svc.Databases != nil {
		runtimeState = svc.Databases.Runtime(r, db.ID)
		if tab == "logs" {
			if lines, lerr := svc.Databases.Logs(r, db.ID); lerr == nil {
				for _, l := range lines {
					logs = append(logs, l.Text)
				}
			}
		}
	}

	return inertia.Render("databases/Show", inertia.Props{
		"tab":            tab,
		"database":       db,
		"project_name":   projectName,
		"runtime_state":  runtimeState,
		"database_names": names,
		"connection": inertia.Props{
			"host":     host,
			"port":     port,
			"database": db.DatabaseName,
			"username": db.Username,
			"password": password,
			"uri":      uri,
		},
		"backups":        backups,
		"s3_connections": s3Conns,
		"logs":           logs,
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

	if svc := services.From(r); svc != nil && svc.Databases != nil {
		if err := svc.Databases.Delete(r, db.ID); err != nil {
			return web.Fail(err)
		}
	} else {
		if err := st.DeleteDBInstance(r, db.ID); err != nil {
			return web.Fail(err)
		}
	}

	notifyDatabase(r, "database.delete", db, "")
	return web.RedirectRoute("databases.index")
}

func notifyDatabase(r *web.Request, action string, db store.DBInstance, detail string) {
	user := models.CurrentUser(r)
	if user != nil {
		if err := services.Store(r).AddEvent(r, store.Event{
			UserID:     user.ID,
			Actor:      user.Email,
			Action:     action,
			TargetType: "database",
			TargetID:   db.ID,
			TargetName: db.Name,
			Detail:     detail,
		}); err != nil {
			slog.ErrorContext(r, "record event", "action", action, "error", err)
		}
	}
	if team := teams.FromContext(r); team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{
			OrgID:    team.ID,
			Resource: "databases",
			ID:       db.ID,
		})
	}
}
