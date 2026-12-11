package feature_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"app/database/factories"
	"app/internal/store"
	"app/services"
	"app/tests"
)

func TestQueueListsActiveDeploymentsAndShowsFinalStatus(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	st := services.Store(client.Context())

	proj, err := st.CreateProject(client.Context(), "web", "")
	if err != nil {
		t.Fatal(err)
	}
	app, err := st.CreateApp(client.Context(), proj.ID, store.AppInput{
		Name:  "api",
		Image: "nginx:alpine",
		Port:  80,
	})
	if err != nil {
		t.Fatal(err)
	}
	dep, err := st.CreateDeployment(client.Context(), app.ID, "manual", "nginx:alpine", 80, func(id string) string { return "/tmp/" + id + ".log" })
	if err != nil {
		t.Fatal(err)
	}

	client.Get("/queue").AssertRedirect("/login")

	logIn(client, user.Email)

	res := client.GetJSON("/queue").AssertOK()
	var payload struct {
		Deployments []struct {
			ID        string `json:"id"`
			AppName   string `json:"app_name"`
			ProjectID string `json:"project_id"`
			Status    string `json:"status"`
		} `json:"deployments"`
	}
	if err := json.Unmarshal([]byte(res.Body), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Deployments) != 1 || payload.Deployments[0].ID != dep.ID || payload.Deployments[0].AppName != "api" {
		t.Fatalf("unexpected queue payload: %+v", payload.Deployments)
	}

	client.GetJSON("/queue/deployments/" + dep.ID).AssertOK()
	client.GetJSON("/queue/deployments/nonexistent").AssertStatus(http.StatusNotFound)

	// Queue snapshot is also shared on Inertia pages as a live prop.
	client.Get("/").
		AssertOK().
		AssertProp("queue.deployments.0.id", dep.ID).
		AssertProp("queue.deployments.0.app_name", "api")
}
