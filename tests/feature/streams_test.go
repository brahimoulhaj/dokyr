package feature_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"app/database/factories"
	panelauth "app/internal/auth"
	"app/internal/store"
	"app/services"
	"app/tests"
)

func TestDeploymentLogSSEStream(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User.State(factories.Admin))
	st := services.Store(client.Context())

	proj, err := st.CreateProject(client.Context(), "sse-proj", "")
	if err != nil {
		t.Fatal(err)
	}
	app, err := st.CreateApp(client.Context(), proj.ID, store.AppInput{Name: "api", Image: "nginx:alpine", Port: 80})
	if err != nil {
		t.Fatal(err)
	}

	logFile := filepath.Join(t.TempDir(), "deploy.log")
	if err := os.WriteFile(logFile, []byte("pulling image\ncontainer healthy\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dep, err := st.CreateDeployment(client.Context(), app.ID, "manual", "nginx:alpine", 80, func(string) string { return logFile })
	if err != nil {
		t.Fatal(err)
	}
	if err := st.FinishDeployment(client.Context(), dep.ID, store.DeploySucceeded, ""); err != nil {
		t.Fatal(err)
	}

	secret := "dokyr_" + panelauth.NewToken()
	if _, err := st.CreateAPIToken(client.Context(), admin.ID, "cli", panelauth.HashToken(secret)); err != nil {
		t.Fatal(err)
	}

	res := client.WithHeader("Authorization", "Bearer "+secret).Get("/api/deployments/" + dep.ID + "/log/stream").AssertOK()
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("expected text/event-stream, got %q", ct)
	}
	if !strings.Contains(res.Body, "pulling image") || !strings.Contains(res.Body, "container healthy") || !strings.Contains(res.Body, "event: done") {
		t.Fatalf("unexpected SSE body:\n%s", res.Body)
	}

	// Browser session route requires auth.
	client.Get("/deployments/" + dep.ID + "/log/stream").AssertRedirect("/login")
	client.ActingAs(&admin).Get("/deployments/" + dep.ID + "/log/stream").AssertOK()
}

func TestTerminalWebSocketGuards(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User.State(factories.Admin))
	maintainer := client.Create(factories.User.State(factories.Maintainer))

	client.Get("/ws/host-terminal").AssertRedirect("/login")
	client.ActingAs(&maintainer).Get("/ws/host-terminal").AssertForbidden()

	// Locked admin gets 403 until unlocked via /host-terminal/unlock.
	logIn(client, admin.Email)
	client.Get("/ws/host-terminal").AssertForbidden()

	client.PostJSON("/host-terminal/unlock", map[string]any{"password": "password"}).AssertNoContent()
	client.Get("/ws/host-terminal").AssertStatus(http.StatusServiceUnavailable)
}
