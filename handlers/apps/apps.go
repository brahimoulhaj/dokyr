package apps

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
	"app/internal/templates"
	"app/models"
	"app/services"
	"app/teams"
)

type StoreInput struct {
	Name        string  `json:"name"`
	SourceType  string  `json:"source_type"`
	Template    string  `json:"template"`
	Image       string  `json:"image"`
	RegistryID  string  `json:"registry_id"`
	GitRepo     string  `json:"git_repo"`
	GitBranch   string  `json:"git_branch"`
	GitSourceID string  `json:"git_source_id"`
	Port        int     `json:"port"`
	CPULimit    float64 `json:"cpu_limit"`
	MemoryMB    int64   `json:"memory_mb"`
}

func (f *StoreInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(64)),
		rule.Field(&f.Port, rule.Min(0), rule.Max(65535)),
	)
}

func Create(r *web.Request) *web.Response {
	projectID := r.PathValue("id")
	st := services.Store(r)
	proj, err := st.GetProject(r, projectID)
	if errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	rawRegs, err := st.ListRegistries(r)
	if err != nil {
		return web.Fail(err)
	}
	registries := make([]inertia.Props, len(rawRegs))
	for i, reg := range rawRegs {
		registries[i] = inertia.Props{"id": reg.ID, "name": reg.Name, "host": reg.Server}
	}

	rawGit, err := st.ListGitConnections(r)
	if err != nil {
		return web.Fail(err)
	}
	gitSources := make([]inertia.Props, len(rawGit))
	for i, g := range rawGit {
		gitSources[i] = inertia.Props{"id": g.ID, "name": g.Name, "provider": g.Type}
	}

	catalog := templates.All()
	tpls := make([]inertia.Props, len(catalog))
	for i, tpl := range catalog {
		tpls[i] = inertia.Props{
			"id":       tpl.ID,
			"name":     tpl.Name,
			"category": tpl.Category,
			"summary":  tpl.Description,
			"image":    tpl.Image,
			"port":     tpl.Port,
			"has_db":   tpl.Database != nil,
		}
	}

	return inertia.Render("apps/Create", inertia.Props{
		"project":     inertia.Props{"id": proj.ID, "name": proj.Name},
		"registries":  registries,
		"git_sources": gitSources,
		"templates":   tpls,
	})
}

func Store(r *web.Request) *web.Response {
	projectID := r.PathValue("id")
	st := services.Store(r)
	if _, err := st.GetProject(r, projectID); errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if err != nil {
		return web.Fail(err)
	}

	form, err := r.Validate[StoreInput]()
	if err != nil {
		return web.Fail(err)
	}

	var in store.AppInput
	switch form.SourceType {
	case "template":
		tpl, ok := templates.Get(form.Template)
		if !ok {
			return web.Invalid("template", "unknown template")
		}
		in, err = tpl.AppInput(form.Name)
		if err != nil {
			return web.Fail(err)
		}
	case "git":
		repo := strings.TrimSpace(form.GitRepo)
		if repo == "" {
			return web.Invalid("git_repo", "repository URL is required")
		}
		branch := strings.TrimSpace(form.GitBranch)
		if branch == "" {
			branch = "main"
		}
		in = store.AppInput{
			Name:       form.Name,
			SourceType: "git",
			Git: store.GitSource{
				Repository:   repo,
				Branch:       branch,
				ConnectionID: form.GitSourceID,
			},
			Port:     form.Port,
			CPULimit: form.CPULimit,
			MemoryMB: form.MemoryMB,
		}
	default:
		image := strings.TrimSpace(form.Image)
		if image == "" {
			return web.Invalid("image", "Docker image is required")
		}
		in = store.AppInput{
			Name:       form.Name,
			SourceType: "image",
			Image:      image,
			RegistryID: form.RegistryID,
			Port:       form.Port,
			CPULimit:   form.CPULimit,
			MemoryMB:   form.MemoryMB,
		}
	}

	app, err := st.CreateApp(r, projectID, in)
	if errors.Is(err, store.ErrConflict) {
		return web.Invalid("name", "an app with this name already exists in this project")
	}
	if err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	if err := st.AddEvent(r, store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     "app.create",
		TargetType: "app",
		TargetID:   app.ID,
		TargetName: app.Name,
		Detail:     app.Image,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "app.create", "error", err)
	}

	if team := teams.FromContext(r); team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{
			OrgID:    team.ID,
			Resource: "apps",
			ID:       app.ID,
		})
	}

	return web.Redirect("/projects/" + projectID + "/apps/" + app.ID)
}
