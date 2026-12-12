package feature_test

import (
	"testing"

	"app/jobs"

	"app/tests"
)

func TestScheduledBackgroundJobsRunCleanly(t *testing.T) {
	client := tests.New(t)
	client.Attempt(jobs.CollectMetrics{}).AssertSucceeded()
	client.Attempt(jobs.CheckAppHealth{}).AssertSucceeded()
	client.Attempt(jobs.RunBackupSchedules{}).AssertSucceeded()
	client.Attempt(jobs.CheckUpdates{}).AssertSucceeded()
}
