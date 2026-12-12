package backups

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/internal/selfbackup"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/teams"
)

func allowed(r *web.Request, ownerOnly bool) bool {
	team := teams.FromContext(r)
	return team != nil && (team.Role == models.Owner || (!ownerOnly && team.Role == models.Admin)) && (!services.From(r).MultiTenant || models.CurrentUser(r).PlatformAdmin)
}

type panelBackupJSON struct {
	Enabled        bool                    `json:"enabled"`
	S3ConnectionID string                  `json:"s3_connection_id"`
	Schedule       string                  `json:"schedule"`
	Keep           int                     `json:"keep"`
	HasPassphrase  bool                    `json:"has_passphrase"`
	Configured     bool                    `json:"configured"`
	NextRunAt      *time.Time              `json:"next_run_at"`
	Status         store.PanelBackupStatus `json:"status"`
	Running        bool                    `json:"running"`
}
type panelBackupInput struct {
	Enabled        bool   `json:"enabled"`
	S3ConnectionID string `json:"s3_connection_id"`
	Schedule       string `json:"schedule"`
	Keep           int    `json:"keep"`
	// Passphrase: empty keeps the saved one.
	Passphrase string `json:"passphrase"`
}

func Index(r *web.Request) *web.Response {
	if !allowed(r, false) {
		return web.Abort(http.StatusForbidden)
	}
	st := services.Store(r)
	conns, err := st.ListS3Connections(r)
	if err != nil {
		return web.Fail(err)
	}
	choices := make([]map[string]string, 0, len(conns))
	for _, c := range conns {
		choices = append(choices, map[string]string{"id": c.ID, "name": c.Name, "bucket": c.Bucket})
	}
	out := panelBackupJSON{Schedule: "0 3 * * *", Keep: 14}
	cfg, err := st.GetPanelBackupConfig(r)
	if err == nil {
		out.Configured = true
		out.Enabled, out.S3ConnectionID, out.Schedule, out.Keep = cfg.Enabled, cfg.S3ConnectionID, cfg.Schedule, cfg.Keep
		out.HasPassphrase = cfg.Passphrase != ""
	} else if !errors.Is(err, store.ErrNoBackupConfig) {
		return web.Fail(err)
	}
	out.Status, err = st.GetPanelBackupStatus(r)
	if err != nil {
		return web.Fail(err)
	}
	svc := services.From(r)
	files := []selfbackup.Object{}
	listError := ""
	if b := svc.PanelBackups; b != nil {
		out.NextRunAt = b.NextRun(r)
		out.Running = b.Running()
		jobs, err := st.PanelJobs(r, models.CurrentUser(r).ID)
		if err != nil {
			return web.Fail(err)
		}
		for _, j := range jobs {
			if j.Kind == "backup.run" && (j.Status == "running" || j.Status == "queued") {
				out.Running = true
			}
		}
		if out.Configured && !out.Running {
			ctx, cancel := context.WithTimeout(r, 12*time.Second)
			defer cancel()
			files, err = b.List(ctx)
			if err != nil {
				listError = err.Error()
			}
		}
	}
	orphans := []inertia.Props{}
	if svc.Executor != nil {
		containers, err := svc.Orphans(st).List(r)
		if err == nil {
			for _, c := range containers {
				orphans = append(orphans, inertia.Props{"id": c.ID, "name": c.Name, "image": c.Image, "kind": c.Kind, "state": c.State, "created_at": c.CreatedAt})
			}
		}
	}
	return inertia.Render("Backups", inertia.Props{"backup": out, "connections": choices, "files": files, "list_error": listError, "orphans": orphans, "owner": allowed(r, true)})
}

func Update(r *web.Request) *web.Response {
	if !allowed(r, false) {
		return web.Abort(http.StatusForbidden)
	}
	in, err := r.Bind[panelBackupInput]()
	if err != nil {
		return web.Fail(err)
	}
	in.Schedule = strings.TrimSpace(in.Schedule)
	if _, err := selfbackup.ParseSchedule(in.Schedule); err != nil {
		return web.Invalid("schedule", err.Error())
	}
	if in.Keep < 1 || in.Keep > 365 {
		return web.Invalid("keep", "Keep between 1 and 365 backups.")
	}
	st := services.Store(r)
	if err := st.InOrg(r, store.KindS3Connection, in.S3ConnectionID); err != nil {
		return web.Invalid("s3_connection_id", "Choose a storage connection belonging to this team.")
	}
	old, err := st.GetPanelBackupConfig(r)
	if err != nil && !errors.Is(err, store.ErrNoBackupConfig) {
		return web.Fail(err)
	}
	if (in.Passphrase != "" || old.Passphrase == "") && len(in.Passphrase) < selfbackup.MinPassphrase {
		return web.Invalid("passphrase", "Use a passphrase of at least 12 characters.")
	}
	if err := st.SetPanelBackupConfig(r, store.PanelBackupConfig{Enabled: in.Enabled, S3ConnectionID: in.S3ConnectionID, Schedule: in.Schedule, Keep: in.Keep, Passphrase: in.Passphrase}); err != nil {
		return web.Fail(err)
	}
	return web.Redirect("/backups")
}

func Run(r *web.Request) *web.Response {
	if !allowed(r, false) {
		return web.Abort(http.StatusForbidden)
	}
	b := services.From(r).PanelBackups
	if b == nil {
		return web.Abort(http.StatusServiceUnavailable)
	}
	if _, err := services.Store(r).QueuePanelJob(r, store.PanelJob{UserID: models.CurrentUser(r).ID, Kind: "backup.run", Resource: "panel-backup", Label: "Back up panel", Href: "/backups"}); err != nil {
		return web.Invalid("backup", err.Error())
	}
	return web.Redirect("/backups")
}

func Download(r *web.Request) *web.Response {
	if !allowed(r, false) {
		return web.Abort(http.StatusForbidden)
	}
	b := services.From(r).PanelBackups
	if b == nil {
		return web.Abort(http.StatusServiceUnavailable)
	}
	name := r.PathValue("name")
	body, err := b.Download(r, name)
	if errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}
	return web.Attachment(name, body)
}

func Inspect(r *web.Request) *web.Response { return restore(r, false) }
func Restore(r *web.Request) *web.Response { return restore(r, true) }
func restore(r *web.Request, stage bool) *web.Response {
	if !allowed(r, true) {
		return web.Abort(http.StatusForbidden)
	}
	b := services.From(r).PanelBackups
	if b == nil {
		return web.Abort(http.StatusServiceUnavailable)
	}
	in, err := r.Bind[struct {
		Passphrase string `json:"passphrase"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	name := r.PathValue("name")
	id, err := services.From(r).QueueBackupCheck(r, name, in.Passphrase, stage)
	if err != nil {
		return web.JSON(map[string]string{"message": err.Error()}).WithStatus(http.StatusConflict)
	}
	return web.JSON(map[string]string{"id": id}).WithStatus(http.StatusAccepted)
}

func RemoveOrphan(r *web.Request) *web.Response {
	if !allowed(r, false) {
		return web.Abort(http.StatusForbidden)
	}
	if services.From(r).Executor == nil {
		return web.Abort(http.StatusServiceUnavailable)
	}
	if _, err := services.Store(r).QueuePanelJob(r, store.PanelJob{UserID: models.CurrentUser(r).ID, Kind: "orphan.remove", Resource: "orphan:" + r.PathValue("id"), Argument: r.PathValue("id"), Label: "Remove orphaned container", Href: "/backups"}); err != nil {
		return web.Invalid("orphan", err.Error())
	}
	return web.Redirect("/backups")
}
