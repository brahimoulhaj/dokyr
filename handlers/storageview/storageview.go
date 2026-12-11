package storageview

import (
	"errors"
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

type Query struct {
	Tab string `json:"tab"`
}

type ObjectStoreInput struct {
	Enabled bool   `json:"enabled"`
	Domain  string `json:"domain"`
	TLSMode string `json:"tls_mode"`
}

type ConnectionInput struct {
	Name      string `json:"name"`
	Endpoint  string `json:"endpoint"`
	Region    string `json:"region"`
	Bucket    string `json:"bucket"`
	Prefix    string `json:"prefix"`
	AccessKey string `json:"access_key"`
	SecretKey string `json:"secret_key"`
	UseSSL    bool   `json:"use_ssl"`
	PathStyle bool   `json:"path_style"`
}

func (f *ConnectionInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(64)),
		rule.Field(&f.Endpoint, rule.Required),
		rule.Field(&f.Bucket, rule.Required),
		rule.Field(&f.AccessKey, rule.Required),
		rule.Field(&f.SecretKey, rule.Required),
	)
}

func Index(r *web.Request) *web.Response {
	st := services.Store(r)
	settings, err := st.GetObjectStoreSettings(r)
	if err != nil {
		return web.Fail(err)
	}
	keys, err := st.ListS3AccessKeys(r, "")
	if err != nil {
		return web.Fail(err)
	}
	connections, err := st.ListS3Connections(r)
	if err != nil {
		return web.Fail(err)
	}

	q, err := r.Query[Query]()
	if err != nil {
		return web.Fail(err)
	}
	tab := "builtin"
	if q.Tab == "connections" || q.Tab == "keys" {
		tab = q.Tab
	}

	state := "off"
	if svc := services.From(r); svc != nil && svc.ObjectStore != nil {
		state = svc.ObjectStore.State(r)
	} else if settings.Enabled {
		state = "running"
	}

	return inertia.Render("Storage", inertia.Props{
		"tab":         tab,
		"settings":    settings,
		"state":       state,
		"keys":        keys,
		"connections": connections,
	})
}

func UpdateObjectStore(r *web.Request) *web.Response {
	team := teams.FromContext(r)
	if team == nil || (team.Role != models.Owner && team.Role != models.Admin) {
		return web.Abort(http.StatusForbidden)
	}

	in, err := r.Bind[ObjectStoreInput]()
	if err != nil {
		return web.Fail(err)
	}

	if svc := services.From(r); svc != nil && svc.ObjectStore != nil {
		if _, err := svc.ObjectStore.Configure(r, in.Enabled, strings.TrimSpace(in.Domain), strings.TrimSpace(in.TLSMode)); err != nil {
			return web.Redirect("/storage?tab=builtin").With("status", "storage-error: "+err.Error())
		}
		_ = svc.ObjectStore.Apply(r)
		if svc.Proxy != nil {
			_ = svc.Proxy.Apply(r)
		}
	} else {
		if err := services.Store(r).SetObjectStoreSettings(r, store.ObjectStoreSettings{
			Enabled: in.Enabled,
			Domain:  strings.TrimSpace(in.Domain),
			TLSMode: strings.TrimSpace(in.TLSMode),
		}); err != nil {
			return web.Fail(err)
		}
	}

	dispatchStorageChanged(r)
	return web.Redirect("/storage?tab=builtin").With("status", "storage-updated")
}

func StoreConnection(r *web.Request) *web.Response {
	form, err := r.Validate[ConnectionInput]()
	if err != nil {
		return web.Fail(err)
	}

	if _, err := services.Store(r).CreateS3Connection(r, store.S3Input{
		Name:      strings.TrimSpace(form.Name),
		Endpoint:  strings.TrimSpace(form.Endpoint),
		Region:    strings.TrimSpace(form.Region),
		Bucket:    strings.TrimSpace(form.Bucket),
		Prefix:    strings.TrimSpace(form.Prefix),
		AccessKey: strings.TrimSpace(form.AccessKey),
		SecretKey: form.SecretKey,
		UseSSL:    form.UseSSL,
		PathStyle: form.PathStyle,
	}); errors.Is(err, store.ErrConflict) {
		return web.Invalid("name", "an S3 connection with this name already exists")
	} else if err != nil {
		return web.Fail(err)
	}

	dispatchStorageChanged(r)
	return web.Redirect("/storage?tab=connections")
}

func DestroyConnection(r *web.Request) *web.Response {
	if err := services.Store(r).DeleteS3Connection(r, r.PathValue("id")); errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if err != nil {
		return web.Fail(err)
	}

	dispatchStorageChanged(r)
	return web.Redirect("/storage?tab=connections")
}

func dispatchStorageChanged(r *web.Request) {
	if team := teams.FromContext(r); team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{
			OrgID:    team.ID,
			Resource: "storage",
		})
	}
}
