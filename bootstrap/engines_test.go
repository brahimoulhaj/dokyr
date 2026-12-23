package bootstrap

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"

	"app/services"
)

// Commands run with `docker exec` next to the serving panel. The engines would delete the
// workspaces of the builds it is running and restart its deployments.
func TestCommandsDoNotStartTheEngines(t *testing.T) {
	dir := t.TempDir()
	// Should the engines start after all, they must not find a Docker daemon.
	t.Setenv("DOCKER_HOST", "tcp://127.0.0.1:1")
	t.Setenv("DOKYR_DATA_DIR", dir)
	workspace := filepath.Join(dir, "builds", "running")
	if err := os.MkdirAll(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	args := os.Args
	t.Cleanup(func() { os.Args = args })

	for _, line := range []string{
		"migrate --force",
		"setup:token",
		"owner:create --email owner@example.test --password strong-password-1",
		"user:reset-password --email owner@example.test --password strong-password-2",
		"panel:version",
		"queue:work --stop-when-empty",
		"schedule:run",
		"route:list",
		"update --check",
	} {
		name, _, _ := strings.Cut(line, " ")
		t.Run(name, func(t *testing.T) {
			os.Args = append([]string{"panel"}, strings.Fields(line)...)
			options := Options()
			options.Env = config.NewEnv(map[string]string{
				"APP_ENV": "local", "APP_KEY": "base64:" + strings.Repeat("A", 43) + "=",
				"DATABASE_URL": "sqlite:" + filepath.Join(dir, "dokyr.db"), "SESSION_DRIVER": "memory",
				"CACHE_STORE": "memory", "QUEUE_CONNECTION": "database", "OTEL_SDK_DISABLED": "true",
			})
			app, err := laravel.New(options)
			if err != nil {
				t.Fatal(err)
			}
			defer app.Close()
			svc := services.From(app.Context(t.Context()))
			defer svc.Close()

			var out bytes.Buffer
			err = app.Call(t.Context(), console.New(nil, &out, &out), os.Args[1:]...)
			// There is no daemon to update the panel with.
			if err != nil && name != "update" {
				t.Errorf("%v\n%s", err, out.String())
			}
			if svc.Deployer != nil || svc.Proxy != nil || svc.Databases != nil || svc.Executor != nil {
				t.Error("the engines started")
			}
			if (svc.Updater != nil) != (name == "update") {
				t.Errorf("updater = %v", svc.Updater)
			}
			if _, err := os.Stat(workspace); err != nil {
				t.Errorf("a running build lost its workspace: %v", err)
			}
		})
	}
}
