package feature_test

import (
	"database/sql"
	"errors"
	"strings"
	"testing"

	"app/database/factories"
	"app/internal/store"
	"app/services"
	"app/tests"
)

func TestPanelJobLifecycle(t *testing.T) {
	c := tests.New(t)
	user := c.Create(factories.User)
	logIn(c, user.Email)
	ctx := c.Context()
	st := services.Store(ctx)
	input := store.PanelJob{UserID: user.ID, Kind: "storage.test", Label: "Check", Resource: "one", Argument: "private-input", Href: "/storage"}
	id, err := st.QueuePanelJob(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.QueuePanelJob(ctx, input); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate: %v", err)
	}
	if jobs, err := st.PanelJobs(ctx, "another"); err != nil || len(jobs) != 0 {
		t.Fatal("visible to another user", err)
	}
	if jobs, err := st.PanelJobs(store.WithOrg(ctx, "another"), user.ID); err != nil || len(jobs) != 0 {
		t.Fatal("visible in another team", err)
	}
	res := c.GetJSON("/queue").AssertOK().AssertJSONPath("jobs.0.status", "queued")
	if strings.Contains(res.Body, "private-input") {
		t.Fatal("private argument exposed")
	}
	job, err := st.ClaimPanelJob(ctx)
	if err != nil || job.ID != id {
		t.Fatal("claim", err)
	}
	if _, err := st.ClaimPanelJob(ctx); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("double claim", err)
	}
	if err := st.UpdatePanelJob(ctx, id, "running", "Checking"); err != nil {
		t.Fatal(err)
	}
	c.GetJSON("/queue").AssertOK().AssertJSONPath("jobs.0.step", "Checking")
	if err := st.RecoverPanelJobs(ctx); err != nil {
		t.Fatal(err)
	}
	c.GetJSON("/queue").AssertOK().AssertJSONPath("jobs.0.status", "failed")
	if _, err := st.QueuePanelJob(ctx, input); err != nil {
		t.Fatal(err)
	}
	job, err = st.ClaimPanelJob(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SavePanelJobResult(ctx, job.ID, map[string]string{"name": "archive"}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdatePanelJob(ctx, job.ID, "succeeded", "Completed"); err != nil {
		t.Fatal(err)
	}
	jobs, err := st.PanelJobs(ctx, user.ID)
	if err != nil || len(jobs) != 2 {
		t.Fatal("missing recent jobs", err)
	}
	for _, j := range jobs {
		if j.ID == job.ID && (j.Status != "succeeded" || string(j.Result) != `{"name":"archive"}`) {
			t.Fatal("missing result")
		}
	}
}

func TestBackgroundStorageCheckEnqueuesBeforeIO(t *testing.T) {
	c := tests.New(t)
	user := c.Create(factories.User)
	logIn(c, user.Email)
	seen := stubS3Check(t, nil)
	c.WithoutRedirects().PostJSON("/storage/connections", s3Body(nil)).AssertStatus(302)
	st := services.Store(c.Context())
	conns, err := st.ListS3Connections(c.Context())
	if err != nil || len(conns) != 1 {
		t.Fatal(err)
	}
	c.PostJSON("/storage/connections/"+conns[0].ID+"/test?background=1", nil).AssertStatus(202)
	if len(*seen) != 1 {
		t.Fatal("ran check during submission")
	}
	c.GetJSON("/queue").AssertOK().AssertJSONPath("jobs.0.kind", "storage.test")
}
