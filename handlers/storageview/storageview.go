package storageview

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/services"
)

type Query struct {
	Tab string `json:"tab"`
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

	return inertia.Render("Storage", inertia.Props{
		"tab":         tab,
		"settings":    settings,
		"keys":        keys,
		"connections": connections,
	})
}
