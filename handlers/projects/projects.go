package projects

import (
	"errors"
	"log/slog"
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
