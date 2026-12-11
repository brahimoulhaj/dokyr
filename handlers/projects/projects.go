package projects

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"go.laravel.com/event"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/events"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/teams"
)

type ShowQuery struct {
	Tab string `json:"tab"`
}

type StoreInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (f *StoreInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(64)),
		rule.Field(&f.Description, rule.Max(500)),
	)
}

type ProjectRow struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	AppCount    int       `json:"app_count"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	store.ProjectSummary
}

func Index(r *web.Request) *web.Response {
	st := services.Store(r)
	list, err := st.ListProjects(r)
	if err != nil {
		return web.Fail(err)
	}
	sums, err := st.ProjectSummaries(r)
	if err != nil {
		return web.Fail(err)
	}

	out := make([]ProjectRow, len(list))
	for i, p := range list {
		out[i] = ProjectRow{
			ID:             p.ID,
			Name:           p.Name,
			Description:    p.Description,
			AppCount:       p.AppCount,
			CreatedAt:      p.CreatedAt,
			UpdatedAt:      p.UpdatedAt,
			ProjectSummary: sums[p.ID],
		}
	}

	return inertia.Render("projects/Index", inertia.Props{
		"projects": out,
	})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StoreInput]()
	if err != nil {
		return web.Fail(err)
	}

	st := services.Store(r)
	p, err := st.CreateProject(r, form.Name, form.Description)
	if errors.Is(err, store.ErrConflict) {
		return web.Invalid("name", "a project with this name already exists")
	}
	if err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	if err := st.AddEvent(r, store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     "project.create",
		TargetType: "project",
		TargetID:   p.ID,
		TargetName: p.Name,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "project.create", "error", err)
	}

	if team := teams.FromContext(r); team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{
			OrgID:    team.ID,
			Resource: "projects",
			ID:       p.ID,
		})
	}

	return web.Redirect("/projects/" + p.ID)
}

type AppItem struct {
	ID                  string `json:"id"`
	Name                string `json:"name"`
	SourceType          string `json:"source_type"`
	Image               string `json:"image"`
	Port                int    `json:"port"`
	DesiredState        string `json:"desired_state"`
	CurrentDeploymentID string `json:"current_deployment_id"`
}

type DatabaseItem struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Engine       string `json:"engine"`
	Version      string `json:"version"`
	Status       string `json:"status"`
	DatabaseName string `json:"database_name"`
}

type RouteItem struct {
	ID          string `json:"id"`
	Hostname    string `json:"hostname"`
	Path        string `json:"path"`
	AppID       string `json:"app_id"`
	AppName     string `json:"app_name"`
	StripPrefix bool   `json:"strip_prefix"`
}

func Show(r *web.Request) *web.Response {
	id := r.PathValue("id")
	st := services.Store(r)
	p, err := st.GetProject(r, id)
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
	tab := "apps"
	switch q.Tab {
	case "apps", "databases", "routing", "environment", "settings":
		tab = q.Tab
	}

	rawApps, err := st.ListApps(r, p.ID)
	if err != nil {
		return web.Fail(err)
	}
	apps := make([]AppItem, len(rawApps))
	appNames := map[string]string{}
	for i, a := range rawApps {
		apps[i] = AppItem{
			ID:                  a.ID,
			Name:                a.Name,
			SourceType:          a.SourceType,
			Image:               a.Image,
			Port:                a.Port,
			DesiredState:        a.DesiredState,
			CurrentDeploymentID: a.CurrentDeploymentID,
		}
		appNames[a.ID] = a.Name
	}

	rawDBs, err := st.ListProjectDBInstances(r, p.ID)
	if err != nil {
		return web.Fail(err)
	}
	dbs := make([]DatabaseItem, len(rawDBs))
	for i, d := range rawDBs {
		dbs[i] = DatabaseItem{
			ID:           d.ID,
			Name:         d.Name,
			Engine:       d.Engine,
			Version:      d.Version,
			Status:       d.Status,
			DatabaseName: d.DatabaseName,
		}
	}

	allRoutes, err := st.AllRoutes(r)
	if err != nil {
		return web.Fail(err)
	}
	routes := make([]RouteItem, 0)
	for _, rt := range allRoutes {
		if rt.ProjectID != p.ID {
			continue
		}
		routes = append(routes, RouteItem{
			ID:          rt.ID,
			Hostname:    rt.Hostname,
			Path:        rt.Path,
			AppID:       rt.AppID,
			AppName:     appNames[rt.AppID],
			StripPrefix: rt.StripPrefix,
		})
	}

	env, inherit, err := st.ProjectEnvironment(r, p.ID)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("projects/Show", inertia.Props{
		"tab": tab,
		"project": inertia.Props{
			"id":          p.ID,
			"name":        p.Name,
			"description": p.Description,
			"app_count":   p.AppCount,
			"created_at":  p.CreatedAt,
			"updated_at":  p.UpdatedAt,
		},
		"apps":        apps,
		"databases":   dbs,
		"routes":      routes,
		"env_count":   len(env),
		"env_inherit": inherit,
	})
}

func Update(r *web.Request) *web.Response {
	id := r.PathValue("id")
	form, err := r.Validate[StoreInput]()
	if err != nil {
		return web.Fail(err)
	}

	st := services.Store(r)
	p, err := st.UpdateProject(r, id, form.Name, form.Description)
	if errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if errors.Is(err, store.ErrConflict) {
		return web.Invalid("name", "a project with this name already exists")
	}
	if err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	if err := st.AddEvent(r, store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     "project.update",
		TargetType: "project",
		TargetID:   p.ID,
		TargetName: p.Name,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "project.update", "error", err)
	}

	if team := teams.FromContext(r); team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{
			OrgID:    team.ID,
			Resource: "projects",
			ID:       p.ID,
		})
	}

	return web.Redirect("/projects/"+p.ID+"?tab=settings").With("status", "project-updated")
}

func Destroy(r *web.Request) *web.Response {
	id := r.PathValue("id")
	st := services.Store(r)
	p, err := st.GetProject(r, id)
	if errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	err = st.DeleteProject(r, p.ID)
	if errors.Is(err, store.ErrConflict) {
		return web.Invalid("project", "delete the project's apps and database instances first")
	}
	if err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	if err := st.AddEvent(r, store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     "project.delete",
		TargetType: "project",
		TargetID:   p.ID,
		TargetName: p.Name,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "project.delete", "error", err)
	}

	if team := teams.FromContext(r); team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{
			OrgID:    team.ID,
			Resource: "projects",
			ID:       p.ID,
		})
	}

	return web.RedirectRoute("projects.index")
}
