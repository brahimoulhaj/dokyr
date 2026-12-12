package feature_test

import (
	"testing"

	"app/database/factories"
	"app/internal/store"
	"app/services"
	"app/tests"
)

func TestNewAppRefusesWithTheOriginalMessages(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	proj, err := services.Store(client.Context()).CreateProject(client.Context(), "shop", "")
	if err != nil {
		t.Fatal(err)
	}
	logIn(client, user.Email)
	path := "/projects/" + proj.ID + "/apps"

	cases := []struct {
		name    string
		body    map[string]any
		field   string
		message string
	}{
		{"bad name", map[string]any{"name": "Web_App", "source_type": "image", "image": "nginx", "port": 80},
			"name", "name must be 1 to 40 lowercase letters, digits or dashes, and not start or end with a dash"},
		{"bad image", map[string]any{"name": "web", "source_type": "image", "image": "not an image", "port": 80},
			"image", "image must be an image reference like nginx:1.27 or ghcr.io/org/app:tag"},
		{"bad port", map[string]any{"name": "web", "source_type": "image", "image": "nginx", "port": 70000},
			"port", "port must be between 1 and 65535"},
		{"bad repo", map[string]any{"name": "web", "source_type": "git", "git_repo": "http://example.com/a/b", "port": 80},
			"git_repo", "git_repository must be the https URL of a repository, like https://github.com/org/app.git, or its SSH URL with a deploy key"},
		{"bad branch", map[string]any{"name": "web", "source_type": "git", "git_repo": "https://github.com/a/b.git", "git_branch": "a..b", "port": 80},
			"git_branch", "git_branch must be a branch name like main or release/2.0"},
		{"bad builder", map[string]any{"name": "web", "source_type": "git", "git_repo": "https://github.com/a/b.git", "builder": "magic", "port": 80},
			"builder", "builder must be auto, dockerfile, railpack, nixpacks, buildpacks or static"},
		{"bad cpu", map[string]any{"name": "web", "source_type": "image", "image": "nginx", "port": 80, "cpu_limit": 300},
			"cpu_limit", "cpu_limit must be between 0 (unlimited) and 256 cores"},
		{"bad memory", map[string]any{"name": "web", "source_type": "image", "image": "nginx", "port": 80, "memory_mb": 3},
			"memory_mb", "memory_limit_mb must be 0 (unlimited) or at least 6"},
		{"bad variable", map[string]any{"name": "web", "source_type": "image", "image": "nginx", "port": 80, "environment": map[string]string{"1BAD": "x"}},
			"environment", "environment variable names must contain letters, digits or underscores and cannot start with a digit; values cannot contain NUL"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			client.PostJSON(path, c.body).AssertInvalid(c.field)
		})
	}

	web := map[string]any{"name": "web", "source_type": "image", "image": "nginx", "port": 80}
	client.WithoutRedirects().PostJSON(path, web).AssertStatus(302)
	client.PostJSON(path, web).AssertInvalid("name")
}

func TestHealthCheckRefusesWithTheOriginalMessages(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	st := services.Store(client.Context())
	proj, _ := st.CreateProject(client.Context(), "shop", "")
	app, err := st.CreateApp(client.Context(), proj.ID, store.AppInput{Name: "web", SourceType: store.SourceImage, Image: "nginx", Port: 80})
	if err != nil {
		t.Fatal(err)
	}
	logIn(client, user.Email)
	url := "/projects/" + proj.ID + "/apps/" + app.ID + "/health"

	client.PutJSON(url, map[string]any{"type": "nope"}).AssertInvalid("type")
	client.PutJSON(url, map[string]any{"type": "http", "path": "no-slash", "interval": 2, "timeout": 5, "retries": 3}).AssertInvalid("type")
	client.PutJSON(url, map[string]any{"type": "tcp", "interval": 0, "timeout": 5, "retries": 3}).AssertInvalid("type")
	client.WithoutRedirects().PutJSON(url, map[string]any{"type": "tcp", "interval": 2, "timeout": 5, "retries": 3}).AssertStatus(302)
}
