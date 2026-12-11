package queue

import (
	"errors"
	"net/http"
	"time"

	"go.laravel.com/web"

	"app/internal/store"
	"app/services"
)

type DeploymentItem struct {
	ID         string     `json:"id"`
	AppID      string     `json:"app_id"`
	AppName    string     `json:"app_name"`
	ProjectID  string     `json:"project_id"`
	Status     string     `json:"status"`
	Image      string     `json:"image,omitempty"`
	CommitSHA  string     `json:"commit_sha,omitempty"`
	Error      string     `json:"error,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

func Index(r *web.Request) *web.Response {
	st := services.Store(r)
	list, err := st.ListUnfinishedDeployments(r)
	if err != nil {
		return web.Fail(err)
	}

	deployments := make([]DeploymentItem, 0, len(list))
	for _, d := range list {
		a, err := st.GetApp(r, d.AppID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return web.Fail(err)
		}
		deployments = append(deployments, DeploymentItem{
			ID:         d.ID,
			AppID:      d.AppID,
			AppName:    a.Name,
			ProjectID:  a.ProjectID,
			Status:     d.Status,
			Image:      d.Image,
			CommitSHA:  d.CommitSHA,
			Error:      d.Error,
			CreatedAt:  d.CreatedAt,
			StartedAt:  optionalTime(d.StartedAt),
			FinishedAt: optionalTime(d.FinishedAt),
		})
	}

	return web.JSON(map[string]any{
		"deployments":         deployments,
		"database_operations": []any{},
		"mail_operation":      nil,
	}).WithHeader("Cache-Control", "no-store")
}

func ShowDeployment(r *web.Request) *web.Response {
	st := services.Store(r)
	d, err := st.GetDeployment(r, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	a, err := st.GetApp(r, d.AppID)
	if errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(DeploymentItem{
		ID:         d.ID,
		AppID:      d.AppID,
		AppName:    a.Name,
		ProjectID:  a.ProjectID,
		Status:     d.Status,
		Image:      d.Image,
		CommitSHA:  d.CommitSHA,
		Error:      d.Error,
		CreatedAt:  d.CreatedAt,
		StartedAt:  optionalTime(d.StartedAt),
		FinishedAt: optionalTime(d.FinishedAt),
	}).WithHeader("Cache-Control", "no-store")
}

func optionalTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}

	return &t
}
