package registries

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"go.laravel.com/event"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/events"
	"app/internal/executor"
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

// registryServer is a registry host with an optional port: no scheme, no path.
var registryServer = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*(:[0-9]{1,5})?$`)

func Index(r *web.Request) *web.Response {
	st := services.Store(r)
	regs, err := st.ListRegistries(r)
	if err != nil {
		return web.Fail(err)
	}
	props, err := registryProps(r)
	if err != nil {
		return web.Fail(err)
	}
	props["registries"] = regs
	return inertia.Render("registry/Index", props)
}

func Builtin(r *web.Request) *web.Response {
	props, err := registryProps(r)
	if err != nil {
		return web.Fail(err)
	}
	props["created_token"], _ = r.Session().Pull[string](createdRegistryTokenKey)
	return inertia.Render("registry/Builtin", props)
}

func registryProps(r *web.Request) (inertia.Props, error) {
	st := services.Store(r)
	settings, err := st.GetRegistrySettings(r)
	if err != nil {
		return nil, err
	}
	tokens, err := st.ListRegistryTokens(r)
	if err != nil {
		return nil, err
	}
	conns, err := st.ListS3Connections(r)
	if err != nil {
		return nil, err
	}
	choices := make([]map[string]string, 0, len(conns))
	for _, c := range conns {
		choices = append(choices, map[string]string{"id": c.ID, "name": c.Name})
	}
	s3, _, err := st.GetSetting(r, store.SettingRegistryS3)
	if err != nil {
		return nil, err
	}
	panel, _, err := st.GetSetting(r, store.SettingPanelDomain)
	if err != nil {
		return nil, err
	}
	state, address := "off", settings.Domain
	if svc := services.From(r); svc != nil && svc.Registry != nil {
		state = svc.Registry.State(r)
		address = svc.Registry.Address(settings)
	} else if settings.Enabled {
		state = "unknown"
	}
	return inertia.Props{
		"settings": settings, "state": state, "address": address, "tokens": tokens,
		"connections": choices, "s3_connection_id": s3, "panel_domain": panel,
	}, nil
}

func Store(r *web.Request) *web.Response {
	in, err := r.Bind[StoreInput]()
	if err != nil {
		return web.Fail(err)
	}
	creds := store.RegistryCredentials{
		Server:   store.NormalizeRegistryServer(in.Server),
		Username: strings.TrimSpace(in.Username),
		Password: in.Password,
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = creds.Server
	}
	switch {
	case len(creds.Server) > 253 || !registryServer.MatchString(creds.Server):
		return web.Invalid("server", "server must be a registry host like ghcr.io or registry.example.com:5000 (docker.io for Docker Hub)")
	case creds.Username == "" || len(creds.Username) > 256 || strings.ContainsAny(creds.Username, " \t\r\n"):
		return web.Invalid("username", "username is required")
	case creds.Password == "" || len(creds.Password) > 4096 || strings.ContainsAny(creds.Password, "\r\n"):
		return web.Invalid("password", "password (or access token) is required")
	case len(name) > 64:
		return web.Invalid("name", "name must be at most 64 characters")
	}

	if svc := services.From(r); svc != nil && svc.Executor != nil {
		ctx, cancel := context.WithTimeout(r, 30*time.Second)
		err := svc.Executor.RegistryLogin(ctx, executor.RegistryAuth{Server: creds.Server, Username: creds.Username, Password: creds.Password})
		cancel()
		switch {
		case errors.Is(err, executor.ErrUnauthorized):
			return web.Invalid("password", creds.Server+" refused the username or password")
		case err != nil:
			return web.Invalid("server", "could not sign in to "+creds.Server+": "+err.Error())
		}
	}

	st := services.Store(r)
	reg, err := st.CreateRegistry(r, name, creds)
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

	if err := st.DeleteRegistry(r, reg.ID); errors.Is(err, store.ErrConflict) {
		return web.Invalid("registry", "an app still pulls from this registry; change or delete the app first")
	} else if err != nil {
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
