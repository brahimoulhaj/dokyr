package cronjobs

import (
	"cmp"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/event"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/events"
	"app/handlers/passkeys"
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

type UpdateInput struct {
	Name     string `json:"name"`
	Schedule string `json:"schedule"`
	Command  string `json:"command"`
	User     string `json:"user"`
	Enabled  bool   `json:"enabled"`
}

// gate refuses a change while host access is off or before the password was confirmed:
// a cron job is a command on the host.
func gate(r *web.Request) *web.Response {
	st := services.Store(r)
	off, _, err := st.GetSetting(r, store.SettingHostTermOff)
	if err != nil {
		return web.Fail(err)
	}
	if off == "true" {
		return web.Invalid("command", "host access is switched off in Settings; cron jobs do not run")
	}
	if !passkeys.HostUnlocked(r) {
		return web.Invalid("command", "confirm your password to change or run cron jobs")
	}
	return nil
}

// defaultUser is the run-as user of Settings; a job never runs as root by omission.
func defaultUser(r *web.Request) (string, error) {
	user, _, err := services.Store(r).GetSetting(r, store.SettingHostTermUsr)
	return strings.TrimSpace(user), err
}

func invalidJob(err error) *web.Response {
	msg := strings.TrimPrefix(err.Error(), hostcron.ErrInvalid.Error()+": ")
	field := "schedule"
	switch {
	case strings.HasPrefix(msg, "the name"):
		field = "name"
	case strings.Contains(msg, "script"):
		field = "command"
	case strings.HasPrefix(msg, "run as"):
		field = "user"
	}
	return web.Invalid(field, msg)
}

const userRequired = "choose the user this job runs as; type root to run it as root"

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

	passkey, _ := passkeys.HasPasskey(r)

	return inertia.Render("CronJobs", inertia.Props{
		"jobs":    jobs,
		"passkey": passkey,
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

	if resp := gate(r); resp != nil {
		return resp
	}
	fallbackUser, err := defaultUser(r)
	if err != nil {
		return web.Fail(err)
	}
	runUser := cmp.Or(strings.TrimSpace(form.User), fallbackUser)
	if runUser == "" {
		return web.Invalid("user", userRequired)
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
		return invalidJob(err)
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

	fallbackUser, err := defaultUser(r)
	if err != nil {
		return web.Fail(err)
	}
	runUser := cmp.Or(strings.TrimSpace(form.User), fallbackUser)
	if runUser == "" {
		return web.Invalid("user", userRequired)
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
		return invalidJob(err)
	}

	// Switching a job off only takes power away: no password, and it works while host access is off.
	turnedOff := existing.Enabled && !checked.Enabled && checked.Name == existing.Name &&
		checked.Schedule == existing.Schedule && checked.Command == existing.Command && checked.User == existing.User
	if !turnedOff {
		if resp := gate(r); resp != nil {
			return resp
		}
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
