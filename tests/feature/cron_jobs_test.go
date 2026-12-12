package feature_test

import (
	"testing"

	"app/database/factories"
	"app/services"
	"app/tests"
)

func TestCronJobsRequiresAdminRole(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User.State(factories.Admin))
	maintainer := client.Create(factories.User.State(factories.Maintainer))

	client.Get("/cron").AssertRedirect("/login")

	client.ActingAs(&maintainer).Get("/cron").AssertForbidden()
	client.ActingAs(&maintainer).PostJSON("/cron", map[string]any{
		"name":     "Blocked",
		"schedule": "0 * * * *",
		"command":  "echo hi",
	}).AssertForbidden()

	client.ActingAs(&admin).Get("/cron").AssertOK().AssertInertia("CronJobs")
}

func TestCronJobsAdminCRUD(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User.State(factories.Admin))
	client.ActingAs(&admin).PostJSON("/host-terminal/unlock", map[string]string{"password": "password"}).AssertNoContent()

	client.ActingAs(&admin).PostJSON("/cron", map[string]any{
		"name":     "Nightly cleanup",
		"schedule": "0 3 * * *",
		"command":  "echo cleanup",
		"user":     "root",
	}).AssertRedirect("/cron")

	st := services.Store(client.Context())
	jobs, err := st.ListCronJobs(client.Context())
	if err != nil {
		t.Fatalf("list cron jobs: %v", err)
	}
	if len(jobs) != 1 || jobs[0].Name != "Nightly cleanup" || !jobs[0].Enabled {
		t.Fatalf("unexpected jobs: %+v", jobs)
	}

	client.ActingAs(&admin).PatchJSON("/cron/"+jobs[0].ID, map[string]any{
		"name":     "Nightly cleanup",
		"schedule": "0 4 * * *",
		"command":  "echo cleanup",
		"user":     "root",
		"enabled":  false,
	}).AssertRedirect("/cron")

	updated, err := st.GetCronJob(client.Context(), jobs[0].ID)
	if err != nil {
		t.Fatalf("get cron job: %v", err)
	}
	if updated.Enabled || updated.Schedule != "0 4 * * *" {
		t.Fatalf("unexpected updated job: %+v", updated)
	}

	client.ActingAs(&admin).Delete("/cron/" + jobs[0].ID).AssertRedirect("/cron")

	remaining, err := st.ListCronJobs(client.Context())
	if err != nil {
		t.Fatalf("list remaining cron jobs: %v", err)
	}
	if len(remaining) != 0 {
		t.Fatalf("expected 0 jobs, got %d", len(remaining))
	}
}
