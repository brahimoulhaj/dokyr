package dashboard

import (
	"errors"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/handlers/metrics"
	"app/internal/store"
	"app/services"
)

type ProjectItem struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	AppCount    int    `json:"app_count"`
}

type ActiveDeploymentItem struct {
	ID        string     `json:"id"`
	AppID     string     `json:"app_id"`
	AppName   string     `json:"app_name"`
	ProjectID string     `json:"project_id"`
	Status    string     `json:"status"`
	Image     string     `json:"image,omitempty"`
	CommitSHA string     `json:"commit_sha,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	StartedAt *time.Time `json:"started_at,omitempty"`
}

type EventItem struct {
	ID         string    `json:"id"`
	Actor      string    `json:"actor"`
	Action     string    `json:"action"`
	TargetType string    `json:"target_type"`
	TargetID   string    `json:"target_id"`
	TargetName string    `json:"target_name"`
	Detail     string    `json:"detail"`
	CreatedAt  time.Time `json:"created_at"`
}

func Show(r *web.Request) *web.Response {
	st := services.Store(r)

	rawProjects, err := st.ListProjects(r)
	if err != nil {
		return web.Fail(err)
	}
	projects := make([]ProjectItem, len(rawProjects))
	for i, p := range rawProjects {
		projects[i] = ProjectItem{
			ID:          p.ID,
			Name:        p.Name,
			Description: p.Description,
			AppCount:    p.AppCount,
		}
	}

	rawActive, err := st.ListUnfinishedDeployments(r)
	if err != nil {
		return web.Fail(err)
	}
	active := make([]ActiveDeploymentItem, 0, len(rawActive))
	for _, d := range rawActive {
		a, err := st.GetApp(r, d.AppID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return web.Fail(err)
		}
		var started *time.Time
		if !d.StartedAt.IsZero() {
			t := d.StartedAt
			started = &t
		}
		active = append(active, ActiveDeploymentItem{
			ID:        d.ID,
			AppID:     d.AppID,
			AppName:   a.Name,
			ProjectID: a.ProjectID,
			Status:    d.Status,
			Image:     d.Image,
			CommitSHA: d.CommitSHA,
			CreatedAt: d.CreatedAt,
			StartedAt: started,
		})
	}

	rawEvents, err := st.ListEvents(r, 8)
	if err != nil {
		return web.Fail(err)
	}
	events := make([]EventItem, len(rawEvents))
	for i, e := range rawEvents {
		events[i] = EventItem{
			ID:         e.ID,
			Actor:      e.Actor,
			Action:     e.Action,
			TargetType: e.TargetType,
			TargetID:   e.TargetID,
			TargetName: e.TargetName,
			Detail:     e.Detail,
			CreatedAt:  e.CreatedAt,
		}
	}

	return inertia.Render("Dashboard", inertia.Props{
		"projects":             projects,
		"active_deployments":   active,
		"events":               events,
		"host_metrics_visible": metrics.HostVisible(r),
	})
}
