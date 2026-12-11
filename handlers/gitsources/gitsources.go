package gitsources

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
	"app/internal/store"
	"app/models"
	"app/services"
	"app/teams"
)

type StoreInput struct {
	Type    string `json:"type"`
	Name    string `json:"name"`
	BaseURL string `json:"base_url"`
	Secret  string `json:"secret"`
}

func (f *StoreInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(64)),
		rule.Field(&f.Type, rule.Required, rule.In("token", "github_app", "ssh")),
		rule.Field(&f.Secret, rule.Required),
	)
}

func Index(r *web.Request) *web.Response {
	raw, err := services.Store(r).ListGitConnections(r)
	if err != nil {
		return web.Fail(err)
	}
	connections := make([]inertia.Props, len(raw))
	for i, c := range raw {
		connections[i] = inertia.Props{
			"id":         c.ID,
			"type":       c.Type,
			"name":       c.Name,
			"base_url":   c.BaseURL,
			"created_at": c.CreatedAt,
		}
	}

	return inertia.Render("Git", inertia.Props{
		"connections": connections,
	})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StoreInput]()
	if err != nil {
		return web.Fail(err)
	}

	st := services.Store(r)
	conn, err := st.CreateGitConnection(r, form.Type, strings.TrimSpace(form.Name), strings.TrimSpace(form.BaseURL), form.Secret)
	if errors.Is(err, store.ErrConflict) {
		return web.Invalid("name", "a Git connection with this name already exists")
	}
	if err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	if err := st.AddEvent(r, store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     "git_source.add",
		TargetType: "git_source",
		TargetID:   conn.ID,
		TargetName: conn.Name,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "git_source.add", "error", err)
	}

	if team := teams.FromContext(r); team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{
			OrgID:    team.ID,
			Resource: "git_sources",
			ID:       conn.ID,
		})
	}

	return web.RedirectRoute("git.index")
}

func Destroy(r *web.Request) *web.Response {
	id := r.PathValue("id")
	st := services.Store(r)
	conn, err := st.GetGitConnection(r, id)
	if errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	if err := st.DeleteGitConnection(r, conn.ID); err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	if err := st.AddEvent(r, store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     "git_source.remove",
		TargetType: "git_source",
		TargetID:   conn.ID,
		TargetName: conn.Name,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "git_source.remove", "error", err)
	}

	if team := teams.FromContext(r); team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{
			OrgID:    team.ID,
			Resource: "git_sources",
			ID:       conn.ID,
		})
	}

	return web.RedirectRoute("git.index")
}
