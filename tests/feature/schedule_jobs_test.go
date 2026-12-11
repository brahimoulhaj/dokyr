package feature_test

import (
	"testing"

	"app/internal/store"
	"app/jobs"
	"app/services"
	"app/tests"
)

func TestScheduledBackgroundJobsRunCleanly(t *testing.T) {
	client := tests.New(t)
	st := services.Store(client.Context())

	if _, err := st.CreateCronJob(client.Context(), store.CronJob{
		Name:     "Every minute",
		Schedule: "* * * * *",
		Command:  "echo ok",
		User:     "root",
		Enabled:  true,
	}); err != nil {
		t.Fatal(err)
	}

	client.Attempt(jobs.RunDueCronJobs{}).AssertSucceeded()
	client.Attempt(jobs.CollectMetrics{}).AssertSucceeded()
	client.Attempt(jobs.CheckAppHealth{}).AssertSucceeded()
	client.Attempt(jobs.RunBackupSchedules{}).AssertSucceeded()
	client.Attempt(jobs.CheckUpdates{}).AssertSucceeded()
}
