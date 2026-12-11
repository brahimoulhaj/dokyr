package registries

import (
	"errors"
	"net/http"
	"strings"

	"go.laravel.com/event"
	"go.laravel.com/web"

	"app/events"
	panelauth "app/internal/auth"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/teams"
)

const createdRegistryTokenKey = "created_registry_token"

type BuiltinInput struct {
	Enabled bool   `json:"enabled"`
	Domain  string `json:"domain"`
	TLSMode string `json:"tls_mode"`
}

func UpdateBuiltin(r *web.Request) *web.Response {
	team := teams.FromContext(r)
	if team == nil || (team.Role != models.Owner && team.Role != models.Admin) {
		return web.Abort(http.StatusForbidden)
	}

	in, err := r.Bind[BuiltinInput]()
	if err != nil {
		return web.Fail(err)
	}

	st := services.Store(r)
	cur, err := st.GetRegistrySettings(r)
	if err != nil {
		return web.Fail(err)
	}
	cur.Enabled = in.Enabled
	cur.Domain = strings.TrimSpace(in.Domain)
	if strings.TrimSpace(in.TLSMode) != "" {
		cur.TLSMode = strings.TrimSpace(in.TLSMode)
	}
	if err := st.SetRegistrySettings(r, cur); err != nil {
		return web.Fail(err)
	}

	if svc := services.From(r); svc != nil {
		if svc.Registry != nil {
			_ = svc.Registry.Apply(r)
		}
		if svc.Proxy != nil {
			_ = svc.Proxy.Apply(r)
		}
	}

	if team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{
			OrgID:    team.ID,
			Resource: "registries",
		})
	}

	return web.RedirectRoute("registry.builtin").With("status", "registry-updated")
}

type TokenInput struct {
	Name  string `json:"name"`
	Scope string `json:"scope"`
}

func StoreToken(r *web.Request) *web.Response {
	in, err := r.Bind[TokenInput]()
	if err != nil {
		return web.Fail(err)
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return web.Invalid("name", "token name is required")
	}
	scope := strings.TrimSpace(in.Scope)
	if scope != "pull" && scope != "push" {
		scope = "push"
	}

	secret := "reg_" + panelauth.NewToken()
	if _, err := services.Store(r).CreateRegistryToken(r, name, scope, secret); errors.Is(err, store.ErrConflict) {
		return web.Invalid("name", "a registry token with this name already exists")
	} else if err != nil {
		return web.Fail(err)
	}

	r.Session().Put(createdRegistryTokenKey, secret)
	return web.RedirectRoute("registry.builtin")
}

func DestroyToken(r *web.Request) *web.Response {
	if err := services.Store(r).DeleteRegistryToken(r, r.PathValue("id")); errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("registry.builtin")
}
