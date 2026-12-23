package metrics

import (
	"context"
	"errors"
	"net/http"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/web"

	"app/internal/store"
	"app/models"
	"app/services"
)

func Show(r *web.Request) *web.Response {
	svc := services.From(r)
	kind := r.PathValue("kind")
	if kind == "apps" {
		if svc.Deployer == nil {
			return unavailable()
		}
		ctx, cancel := context.WithTimeout(r, 5*time.Second)
		defer cancel()
		problems, err := svc.Deployer.AppProblems(ctx)
		if err != nil {
			return unavailable()
		}
		return snapshot(problems)
	}
	if !HostVisible(r) {
		return web.Abort(http.StatusForbidden)
	}

	switch kind {
	case "host":
		if svc.HostMetrics != nil {
			data := svc.HostMetrics.Snapshot()
			if !data.CollectedAt.IsZero() {
				return snapshot(data)
			}
		}
		return unavailable()
	case "docker":
		if svc.DockerStats != nil {
			data := svc.DockerStats.Snapshot()
			if !data.CheckedAt.IsZero() {
				data.Mode = services.Panel(r).Mode()
				return snapshot(data)
			}
		}
		return unavailable()
	case "history":
		return history(r, store.MetricHost, store.MetricHost)
	default:
		return web.Abort(http.StatusNotFound)
	}
}

func AppHistory(r *web.Request) *web.Response {
	id := r.PathValue("app")
	st := services.Store(r)
	if err := st.InOrg(r, store.KindApp, id); errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if err != nil {
		return web.Fail(err)
	}
	app, err := st.GetApp(r, id)
	if err != nil {
		return web.Fail(err)
	}
	if app.ProjectID != r.PathValue("id") {
		return web.Abort(http.StatusNotFound)
	}
	return history(r, "app", id)
}

func DatabaseHistory(r *web.Request) *web.Response {
	id := r.PathValue("id")
	if err := services.Store(r).InOrg(r, store.KindDatabase, id); errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if err != nil {
		return web.Fail(err)
	}
	return history(r, store.KindDatabase, id)
}

func HostVisible(ctx context.Context) bool {
	user := models.CurrentUser(ctx)
	return user != nil && (!services.From(ctx).MultiTenant || user.PlatformAdmin)
}

func snapshot(data any) *web.Response {
	return web.JSON(data).WithHeader("Cache-Control", "no-store")
}

func unavailable() *web.Response {
	return snapshot(map[string]string{"message": "Metrics are unavailable."}).WithStatus(http.StatusServiceUnavailable)
}

type historyQuery struct {
	Range string `json:"range"`
}

type metricRange struct {
	window     time.Duration
	resolution int
	step       int64
}

var metricRanges = map[string]metricRange{
	"1h":  {time.Hour, store.MetricRaw, 10},
	"6h":  {6 * time.Hour, store.MetricRaw, 60},
	"24h": {24 * time.Hour, store.MetricMinute, 240},
	"7d":  {7 * 24 * time.Hour, store.MetricMinute, 1800},
	"30d": {30 * 24 * time.Hour, store.MetricHour, 7200},
}

func history(r *web.Request, kind, id string) *web.Response {
	query, err := r.Query[historyQuery]()
	if err != nil {
		return web.Fail(err)
	}
	if query.Range == "" {
		query.Range = "1h"
	}
	window, ok := metricRanges[query.Range]
	if !ok {
		return snapshot(map[string]string{"message": "Range must be one of 1h, 6h, 24h, 7d, 30d."}).WithStatus(http.StatusBadRequest)
	}
	to := date.Now(r).Unix()
	from := to - int64(window.window/time.Second)
	from -= from % window.step
	points, err := services.Store(r).MetricSeries(r, kind, id, window.resolution, window.step, from, to+1)
	if err != nil {
		return web.Fail(err)
	}
	return snapshot(map[string]any{"range": query.Range, "step": window.step, "from": from, "to": to, "points": points})
}
