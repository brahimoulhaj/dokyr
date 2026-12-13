package queue

import (
	"context"
	"errors"
	"net/http"
	"time"

	"go.laravel.com/web"

	"app/internal/store"
	"app/models"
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

type SnapshotData struct {
	RecentDatabaseOperations []store.DBOperation `json:"recent_database_operations"`
	Jobs                     []store.PanelJob    `json:"jobs"`
	Deployments              []DeploymentItem    `json:"deployments"`
	DatabaseOperations       []store.DBOperation `json:"database_operations"`
	MailOperation            any                 `json:"mail_operation"`
}

func Snapshot(ctx context.Context) (SnapshotData, error) {
	st := services.Store(ctx)
	list, err := st.ListUnfinishedDeployments(ctx)
	if err != nil {
		return SnapshotData{}, err
	}

	deployments := make([]DeploymentItem, 0, len(list))
	for _, d := range list {
		a, err := st.GetApp(ctx, d.AppID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return SnapshotData{}, err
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

	allOps, err := st.QueueDBOperations(ctx)
	if err != nil {
		return SnapshotData{}, err
	}
	ops, recent := []store.DBOperation{}, []store.DBOperation{}
	for _, op := range allOps {
		op.Detail = ""
		if op.FinishedAt == nil {
			ops = append(ops, op)
		} else {
			recent = append(recent, op)
		}
	}
	jobs := []store.PanelJob{}
	if u := models.CurrentUser(ctx); u != nil {
		jobs, err = st.PanelJobs(ctx, u.ID)
		if err != nil {
			return SnapshotData{}, err
		}
		svc := services.From(ctx)
		if svc.VolumeBackups != nil {
			jobs = append(jobs, svc.VolumeBackups.Active(ctx)...)
		}
		if svc.PanelBackups != nil && u.PlatformAdmin {
			if started := svc.PanelBackups.StartedAt(); started != nil {
				tracked := false
				for _, job := range jobs {
					if (job.Kind == "backup.run" || job.Kind == "backup.restore") && job.Status == "running" {
						tracked = true
					}
				}
				if !tracked {
					jobs = append(jobs, store.PanelJob{ID: "panel-backup", Label: "Back up panel", Kind: "backup", Href: "/backups", Status: "running", CreatedAt: *started, StartedAt: started})
				}
			}
		}
		if !svc.MultiTenant && u.PlatformAdmin {
			cron, err := st.ActiveCronJobs(ctx)
			if err != nil {
				return SnapshotData{}, err
			}
			jobs = append(jobs, cron...)
		}
		if mail := svc.Mail; mail != nil && u.PlatformAdmin {
			if op, ok := mail.Operation(); ok && op.Running {
				jobs = append(jobs, store.PanelJob{ID: "mail-" + op.ID, Kind: "mail", Label: "Mail · " + op.Action, Status: "running", Step: op.Step, Href: "/mail", CreatedAt: op.StartedAt, StartedAt: &op.StartedAt})
			}
		}
	}
	return SnapshotData{Jobs: jobs,
		Deployments:        deployments,
		DatabaseOperations: ops, RecentDatabaseOperations: recent,
		MailOperation: nil,
	}, nil
}

func Index(r *web.Request) *web.Response {
	snap, err := Snapshot(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(snap).WithHeader("Cache-Control", "no-store")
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

	if err := st.InOrg(r, store.KindApp, d.AppID); errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if err != nil {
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
