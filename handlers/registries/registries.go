package registries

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
	Name     string `json:"name"`
	Server   string `json:"server"`
	Username string `json:"username"`
	Password string `json:"password"`
}

func (f *StoreInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(64)),
		rule.Field(&f.Server, rule.Required, rule.Max(253)),
	)
}

func Index(r *web.Request) *web.Response {
	st := services.Store(r)
	regs, err := st.ListRegistries(r)
	if err != nil {
		return web.Fail(err)
	}
	builtin, err := st.GetRegistrySettings(r)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("registry/Index", inertia.Props{
		"registries": regs,
		"builtin":    builtin,
	})
}

func Builtin(r *web.Request) *web.Response {
	st := services.Store(r)
	settings, err := st.GetRegistrySettings(r)
	if err != nil {
		return web.Fail(err)
	}
	tokens, err := st.ListRegistryTokens(r)
	if err != nil {
		return web.Fail(err)
	}

	state := "off"
	if svc := services.From(r); svc != nil && svc.Registry != nil {
		state = svc.Registry.State(r)
	} else if settings.Enabled {
		state = "running"
	}
	createdToken, _ := r.Session().Pull[string](createdRegistryTokenKey)

	return inertia.Render("registry/Builtin", inertia.Props{
		"settings":      settings,
		"state":         state,
		"tokens":        tokens,
		"created_token": createdToken,
	})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StoreInput]()
	if err != nil {
		return web.Fail(err)
	}

	st := services.Store(r)
	reg, err := st.CreateRegistry(r, form.Name, store.RegistryCredentials{
		Server:   strings.TrimSpace(form.Server),
		Username: strings.TrimSpace(form.Username),
		Password: form.Password,
	})
	if errors.Is(err, store.ErrConflict) {
		return web.Invalid("name", "a registry with this name already exists")
	}
	if err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	if err := st.AddEvent(r, store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     "registry.add",
		TargetType: "registry",
		TargetID:   reg.ID,
		TargetName: reg.Name,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "registry.add", "error", err)
	}

	if team := teams.FromContext(r); team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{
			OrgID:    team.ID,
			Resource: "registries",
			ID:       reg.ID,
		})
	}

	return web.RedirectRoute("registry.index")
}

func Destroy(r *web.Request) *web.Response {
	id := r.PathValue("id")
	st := services.Store(r)
	reg, err := st.GetRegistry(r, id)
	if errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	if err := st.DeleteRegistry(r, reg.ID); err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	if err := st.AddEvent(r, store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     "registry.remove",
		TargetType: "registry",
		TargetID:   reg.ID,
		TargetName: reg.Name,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "registry.remove", "error", err)
	}

	if team := teams.FromContext(r); team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{
			OrgID:    team.ID,
			Resource: "registries",
			ID:       reg.ID,
		})
	}

	return web.RedirectRoute("registry.index")
}
