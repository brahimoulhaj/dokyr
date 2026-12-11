package search

import (
	"net/http"

	"go.laravel.com/web"

	"app/services"
)

type Query struct {
	Q string `json:"q"`
}

func Index(r *web.Request) *web.Response {
	q, err := r.Query[Query]()
	if err != nil {
		return web.Fail(err)
	}
	if len(q.Q) > 256 {
		return web.JSON(map[string]string{
			"message": "Search is limited to 256 bytes",
		}).WithStatus(http.StatusBadRequest)
	}

	items, truncated, err := services.Store(r).SearchResources(r, q.Q)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{
		"items":     items,
		"truncated": truncated,
	})
}
