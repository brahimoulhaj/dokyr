package databases

import (
	"errors"
	"log/slog"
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
	VPC          *string `json:"vpc"`
	WorkerID     string  `json:"worker_id"`
	// AppID is the app this instance is made for: its page opens again to connect it.
	AppID string `json:"app_id"`
}

func (f *StoreInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(64)),
		rule.Field(&f.Engine, rule.Required, rule.In("postgres", "mariadb")),
		rule.Field(&f.ProjectID, rule.Required),
	)
}

type destroyInput struct {
	Name string `json:"name"`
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

	summaries, err := st.DBInstanceSummaries(r)
	if err != nil {
		return web.Fail(err)
	}
	type databaseRow struct {
		store.DBInstance
		store.DBInstanceSummary
		Runtime string `json:"runtime"`
	}
	rows := make([]databaseRow, 0, len(dbs))
	for _, d := range dbs {
		row := databaseRow{DBInstance: d, DBInstanceSummary: summaries[d.ID]}
		if svc := services.From(r).Databases; svc != nil && d.Status == "running" {
			row.Runtime = svc.Runtime(r, d.ID)
		}
		rows = append(rows, row)
	}

	deleted, err := st.ListOrphanDBBackups(r)
	if err != nil {
		return web.Fail(err)
	}
	visible := make([]store.OrphanDBBackup, 0, len(deleted))
	for _, backup := range deleted {
		if err := st.InOrg(r, store.KindS3Connection, backup.S3ConnectionID); errors.Is(err, store.ErrNotFound) {
			continue
		} else if err != nil {
			return web.Fail(err)
		}
		visible = append(visible, backup)
	}

	return inertia.Render("databases/Index", inertia.Props{
		"databases":       rows,
		"deleted_backups": visible,
		"projects":        projects,
		"engines":         database.Engines(),
	})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StoreInput]()
	if err != nil {
		return web.Fail(err)
	}

	if err := services.Store(r).InOrg(r, store.KindProject, form.ProjectID); errors.Is(err, store.ErrNotFound) {
		return web.Invalid("project_id", "project not found")
	} else if err != nil {
		return web.Fail(err)
	}

	if invalid := invalidPlacement(r, form.VPC, form.WorkerID); invalid != nil {
		return invalid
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
		VPC:          form.VPC,
		WorkerID:     form.WorkerID,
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
	if errors.Is(err, database.ErrInvalid) {
		return web.Invalid("name", err.Error())
	}
	if errors.Is(err, store.ErrConflict) {
		return web.Invalid("name", "a database instance with this name already exists in the project")
	}
	if errors.Is(err, database.ErrBusy) {
		return web.Invalid("name", err.Error())
	}
	if err != nil {
		return databaseInputError(err)
	}

	notifyDatabase(r, "database.create", created, created.Engine+" "+created.Version)
	if form.AppID != "" {
		if app, err := services.Store(r).GetApp(r, form.AppID); err == nil && app.ProjectID == created.ProjectID {
			return web.Redirect("/projects/" + app.ProjectID + "/apps/" + app.ID)
		}
	}
	return web.Redirect("/databases/" + created.ID)
}

func invalidPlacement(r *web.Request, vpc *string, worker string) *web.Response {
	if !store.ValidVPC(vpc) {
		return web.Invalid("vpc", "Use a VPC name of up to 48 lowercase letters, digits or hyphens, starting with a letter")
	}
	if worker == "" {
		return nil
	}
	if problem := services.Panel(r).DatabaseTargetProblem(r.Request, teams.Actor(r), worker); problem != "" {
		return web.Invalid("worker_id", problem)
	}
	return nil
}

func Show(r *web.Request) *web.Response {
	db, fail := loadDatabase(r)
	if fail != nil {
		return fail
	}
	st := services.Store(r)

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

	storage := make([]inertia.Props, 0, len(s3Conns))
	for _, c := range s3Conns {
		storage = append(storage, inertia.Props{"id": c.ID, "name": c.Name, "bucket": c.Bucket})
	}

	runtimeState := ""
	if svc := services.From(r).Databases; svc != nil {
		runtimeState = svc.Runtime(r, db.ID)
	}
	projectList, err := st.ListProjects(r)
	if err != nil {
		return web.Fail(err)
	}
	projects := make([]inertia.Props, 0, len(projectList))
	for _, p := range projectList {
		projects = append(projects, inertia.Props{"id": p.ID, "name": p.Name})
	}

	catalog := store.DatabaseCatalog{}
	if tab == "access" && db.Status == "running" && runtimeState == "running" {
		if svc := services.From(r).Databases; svc != nil {
			catalog, err = svc.Catalog(r, db.ID)
		} else {
			catalog, err = st.DatabaseCatalog(r, db.ID)
		}
		if err != nil {
			return web.Fail(err)
		}
	}
	policies, err := st.BackupPolicies(r, db.ID)
	if err != nil {
		return web.Fail(err)
	}
	operations, err := st.ActiveDBOperations(r)
	if err != nil {
		return web.Fail(err)
	}
	busy := false
	for _, op := range operations {
		if op.InstanceID == db.ID {
			busy = true
			break
		}
	}

	return inertia.Render("databases/Show", inertia.Props{
		"tab":               tab,
		"database":          db,
		"project_name":      projectName,
		"runtime_state":     runtimeState,
		"database_names":    names,
		"catalog":           catalog,
		"operation_pending": busy,
		"policies":          policies,
		"host":              database.ContainerName(db.ID),
		"volume":            database.VolumeName(db.ID),
		"projects":          projects,
		"backups":           backups,
		"s3_connections":    storage,
	})
}

func Destroy(r *web.Request) *web.Response {
	db, fail := loadDatabase(r)
	if fail != nil {
		return fail
	}
	st := services.Store(r)

	in, err := r.Bind[destroyInput]()
	if err != nil {
		return web.Fail(err)
	}
	if in.Name != "" && in.Name != db.Name {
		return web.Invalid("operation", "confirm deletion with the instance name")
	}

	if svc := services.From(r); svc != nil && svc.Databases != nil {
		if _, err := svc.Databases.Enqueue(r, db.ID, "delete"); err != nil {
			return databaseInputError(err)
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
