package onboarding

import (
	"time"

	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/internal/store"
	"app/services"
)

const stepCount = 5

type Query struct {
	Step int `json:"step"`
}

type CompleteInput struct {
	To string `json:"to"`
}

func Show(r *web.Request) *web.Response {
	query, err := r.Query[Query]()
	if err != nil {
		return web.Fail(err)
	}
	step := min(max(query.Step, 0), stepCount-1)

	st := services.Store(r)
	_, completed, err := st.GetSetting(r, store.SettingOnboarded)
	if err != nil {
		return web.Fail(err)
	}
	panelDomain, _, err := st.GetSetting(r, store.SettingPanelDomain)
	if err != nil {
		return web.Fail(err)
	}
	storageConns, err := st.ListS3Connections(r)
	if err != nil {
		return web.Fail(err)
	}
	registries, err := st.ListRegistries(r)
	if err != nil {
		return web.Fail(err)
	}
	channels, err := st.ListNotificationChannels(r)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Onboarding", inertia.Props{
		"step":               step,
		"completed":          completed,
		"panel_domain":       panelDomain,
		"storage_count":      len(storageConns),
		"registry_count":     len(registries),
		"notification_count": len(channels),
	})
}

func Store(r *web.Request) *web.Response {
	in, err := r.Bind[CompleteInput]()
	if err != nil {
		return web.Fail(err)
	}

	st := services.Store(r)
	_, done, err := st.GetSetting(r, store.SettingOnboarded)
	if err != nil {
		return web.Fail(err)
	}
	if !done {
		if err := st.SetSetting(r, store.SettingOnboarded, date.Now(r).UTC().Format(time.RFC3339)); err != nil {
			return web.Fail(err)
		}
	}

	if in.To == "/projects" {
		return web.Redirect("/projects")
	}

	return web.RedirectRoute("dashboard")
}
