package registries

import (
	"errors"

	"net/http"
	"regexp"
	"strings"

	"go.laravel.com/event"
	"go.laravel.com/web"

	"app/events"
	panelauth "app/internal/auth"
	"app/internal/proxy"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/teams"
)

const createdRegistryTokenKey = "created_registry_token"

type BuiltinInput struct {
	BuildCache     *bool   `json:"build_cache"`
	Enabled        bool    `json:"enabled"`
	Domain         string  `json:"domain"`
	TLSMode        string  `json:"tls_mode"`
	S3ConnectionID *string `json:"s3_connection_id"`
}

var registryTokenName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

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
	domain := strings.ToLower(strings.TrimSpace(in.Domain))
	tlsMode := strings.TrimSpace(in.TLSMode)
	if tlsMode != "" && !store.ValidTLSMode(tlsMode) {
		return web.Invalid("tls_mode", `tls_mode must be "auto" or "http_only"`)
	}
	if domain != "" || in.Enabled {
		if invalid := validateDomain(r, domain); invalid != nil {
			return invalid
		}
	}
	if in.S3ConnectionID != nil && *in.S3ConnectionID != "" {
		if err := st.InOrg(r, store.KindS3Connection, *in.S3ConnectionID); errors.Is(err, store.ErrNotFound) {
			return web.Invalid("s3_connection_id", "s3_connection_id is not an S3 connection of this panel")
		} else if err != nil {
			return web.Fail(err)
		}
	}

	if in.BuildCache != nil {
		cur.BuildCache = *in.BuildCache
	}
	cur.Enabled = in.Enabled
	cur.Domain = domain
	if tlsMode != "" {
		cur.TLSMode = tlsMode
	}
	if err := st.SetRegistrySettings(r, cur); err != nil {
		return web.Fail(err)
	}
	if in.S3ConnectionID != nil {
		if *in.S3ConnectionID == "" {
			err = st.DeleteSetting(r, store.SettingRegistryS3)
		} else {
			err = st.SetSetting(r, store.SettingRegistryS3, *in.S3ConnectionID)
		}
		if err != nil {
			return web.Fail(err)
		}
	}

	if svc := services.From(r); svc != nil && svc.Registry != nil {
		if _, err := st.QueuePanelJob(r, store.PanelJob{UserID: models.CurrentUser(r).ID, Kind: "registry.apply", Resource: "registry", Label: "Update registry", Href: "/registry"}); err != nil {
			return web.Invalid("enabled", err.Error())
		}
	}
	if team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{
			OrgID:    team.ID,
			Resource: "registries",
		})
	}

	if !cur.Enabled {
		return web.RedirectRoute("registry.index")
	}
	return builtinRedirect(r).With("status", "registry-updated")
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
	name := strings.ToLower(strings.TrimSpace(in.Name))
	scope := strings.TrimSpace(in.Scope)
	if scope == "" {
		scope = store.RegistryPush
	}
	switch {
	case !registryTokenName.MatchString(name):
		return web.Invalid("name", "name must be 1 to 64 lowercase letters, digits, dots, dashes or underscores; it is the docker login username")
	case registrySystemUser(r) == name:
		return web.Invalid("name", name+" is the panel's own account; choose another name")
	case scope != store.RegistryPull && scope != store.RegistryPush:
		return web.Invalid("scope", `scope must be "pull" or "push"`)
	}

	secret := "reg_" + panelauth.NewToken()
	if _, err := services.Store(r).CreateRegistryToken(r, name, scope, secret); errors.Is(err, store.ErrConflict) {
		return web.Invalid("name", "a registry token with this name exists")
	} else if err != nil {
		return web.Fail(err)
	}

	r.Session().Put(createdRegistryTokenKey, secret)
	return builtinRedirect(r)
}

func DestroyToken(r *web.Request) *web.Response {
	if err := services.Store(r).DeleteRegistryToken(r, r.PathValue("id")); errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if err != nil {
		return web.Fail(err)
	}

	return builtinRedirect(r)
}

func registrySystemUser(r *web.Request) string {
	if svc := services.From(r); svc != nil && svc.Registry != nil {
		return svc.Registry.SystemUser()
	}
	return ""
}

func validateDomain(r *web.Request, domain string) *web.Response {
	if err := proxy.ValidHost(domain); err != nil {
		return web.Invalid("domain", "domain must be a hostname of its own like registry.example.com")
	}
	st := services.Store(r)
	panelDomain, _, err := st.GetSetting(r, store.SettingPanelDomain)
	if err != nil {
		return web.Fail(err)
	}
	if domain == panelDomain {
		return web.Invalid("domain", "this hostname is the panel's own domain; the registry needs one of its own")
	}
	objects, err := st.GetObjectStoreSettings(r)
	if err != nil {
		return web.Fail(err)
	}
	if objects.Domain != "" && domain == objects.Domain {
		return web.Invalid("domain", "this hostname is the built-in storage's domain; the registry needs one of its own")
	}
	if mailHost, err := st.MailHost(r); err != nil {
		return web.Fail(err)
	} else if mailHost != "" && domain == mailHost {
		return web.Invalid("domain", "this hostname is the mail server's domain")
	}
	taken, err := st.HostRouted(r, domain)
	if err != nil {
		return web.Fail(err)
	}
	if taken {
		return web.Invalid("domain", "this hostname is already used by an app")
	}
	return nil
}

func builtinRedirect(r *web.Request) *web.Response {
	if r.URL.Query().Get("tab") == "settings" {
		return web.Redirect("/registry/builtin?tab=settings")
	}
	return web.RedirectRoute("registry.builtin")
}
