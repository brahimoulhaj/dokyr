package cronjobs

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/event"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/events"
	"app/internal/hostcron"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/teams"
)

type StoreInput struct {
	Name     string `json:"name"`
	Schedule string `json:"schedule"`
	Command  string `json:"command"`
	User     string `json:"user"`
	Enabled  *bool  `json:"enabled"`
}

func (f *StoreInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Schedule, rule.Required),
		rule.Field(&f.Command, rule.Required),
	)
}

type UpdateInput struct {
	Name     string `json:"name"`
	Schedule string `json:"schedule"`
	Command  string `json:"command"`
	User     string `json:"user"`
	Enabled  bool   `json:"enabled"`
}

func (f *UpdateInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Schedule, rule.Required),
		rule.Field(&f.Command, rule.Required),
	)
}

func isAdmin(r *web.Request) bool {
	team := teams.FromContext(r)
	return team != nil && (team.Role == models.Owner || team.Role == models.Admin)
}

func Index(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}

	st := services.Store(r)
	rawJobs, err := st.ListCronJobs(r)
	if err != nil {
		return web.Fail(err)
	}
	lastRuns, err := st.LastCronRuns(r)
	if err != nil {
		return web.Fail(err)
	}

	now := time.Now().UTC()
	jobs := make([]inertia.Props, len(rawJobs))
	for i, j := range rawJobs {
		var nextRun any
		if j.Enabled {
			if next := hostcron.Next(j.Schedule, now); next != nil {
				nextRun = next.Format(time.RFC3339)
			}
		}
		var lastRun any
		if run, ok := lastRuns[j.ID]; ok {
			lastRun = inertia.Props{
				"id":          run.ID,
				"source":      run.Source,
				"actor":       run.Actor,
				"started_at":  run.StartedAt,
				"finished_at": run.FinishedAt,
				"exit_code":   run.ExitCode,
				"error":       run.Error,
			}
		}
		jobs[i] = inertia.Props{
			"id":         j.ID,
			"name":       j.Name,
			"schedule":   j.Schedule,
			"command":    j.Command,
			"user":       j.User,
			"enabled":    j.Enabled,
			"next_run":   nextRun,
			"last_run":   lastRun,
			"created_at": j.CreatedAt,
		}
	}

	return inertia.Render("CronJobs", inertia.Props{
		"jobs": jobs,
	})
}

func Store(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}

	form, err := r.Validate[StoreInput]()
	if err != nil {
		return web.Fail(err)
	}

	runUser := strings.TrimSpace(form.User)
	if runUser == "" {
		runUser = "root"
	}
	enabled := true
	if form.Enabled != nil {
		enabled = *form.Enabled
	}

	job, err := hostcron.Check(store.CronJob{
		Name:     form.Name,
		Schedule: form.Schedule,
		Command:  form.Command,
		User:     runUser,
		Enabled:  enabled,
	})
	if err != nil {
		return web.Invalid("schedule", strings.TrimPrefix(err.Error(), hostcron.ErrInvalid.Error()+": "))
	}

	st := services.Store(r)
	created, err := st.CreateCronJob(r, job)
	if err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	if err := st.AddEvent(r, store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     "cron_job.create",
		TargetType: "cron_job",
		TargetID:   created.ID,
		TargetName: created.Name,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "cron_job.create", "error", err)
	}

	if team := teams.FromContext(r); team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{
			OrgID:    team.ID,
			Resource: "cron_jobs",
			ID:       created.ID,
		})
	}

	return web.RedirectRoute("cron.index")
}

func Update(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}

	id := r.PathValue("id")
	st := services.Store(r)
	existing, err := st.GetCronJob(r, id)
	if errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	form, err := r.Validate[UpdateInput]()
	if err != nil {
		return web.Fail(err)
	}

	runUser := strings.TrimSpace(form.User)
	if runUser == "" {
		runUser = existing.User
	}

	checked, err := hostcron.Check(store.CronJob{
		ID:       existing.ID,
		Name:     form.Name,
		Schedule: form.Schedule,
		Command:  form.Command,
		User:     runUser,
		Enabled:  form.Enabled,
	})
	if err != nil {
		return web.Invalid("schedule", strings.TrimPrefix(err.Error(), hostcron.ErrInvalid.Error()+": "))
	}

	updated, err := st.UpdateCronJob(r, checked)
	if err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	if err := st.AddEvent(r, store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     "cron_job.update",
		TargetType: "cron_job",
		TargetID:   updated.ID,
		TargetName: updated.Name,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "cron_job.update", "error", err)
	}

	if team := teams.FromContext(r); team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{
			OrgID:    team.ID,
			Resource: "cron_jobs",
			ID:       updated.ID,
		})
	}

	return web.RedirectRoute("cron.index")
}

func Destroy(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}

	id := r.PathValue("id")
	st := services.Store(r)
	deleted, err := st.DeleteCronJob(r, id)
	if errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	if err := st.AddEvent(r, store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     "cron_job.delete",
		TargetType: "cron_job",
		TargetID:   deleted.ID,
		TargetName: deleted.Name,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "cron_job.delete", "error", err)
	}

	if team := teams.FromContext(r); team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{
			OrgID:    team.ID,
			Resource: "cron_jobs",
			ID:       deleted.ID,
		})
	}

	return web.RedirectRoute("cron.index")
}
