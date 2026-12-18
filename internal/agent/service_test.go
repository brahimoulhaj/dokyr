package agent

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"panel/internal/executor"
	"panel/internal/executor/executortest"
	"panel/internal/secret"
	"panel/internal/store"
)

type fakeHost struct {
	*executortest.Fake
	execs []executor.Command
}

func (h *fakeHost) Exec(_ context.Context, _ string, cmd executor.Command) error {
	h.execs = append(h.execs, cmd)
	return nil
}

func openTestStore(t *testing.T) *store.Store {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	box, err := secret.LoadOrCreate(filepath.Join(dir, "key"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UseSecrets(context.Background(), box); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestHermesLifecycleAndConfig(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	host := &fakeHost{Fake: executortest.New()}
	svc := New(ctx, st, host, nil)

	// 1. Create Hermes agent with OpenRouter + Telegram
	a, err := svc.Create(ctx, store.AgentInstance{
		Name:     "hermes-studio",
		Engine:   "hermes",
		Version:  "latest",
		CPULimit: 2,
		MemoryMB: 4096,
		Config: store.AgentConfig{
			Provider:        "openrouter",
			Model:           "anthropic/claude-sonnet-4",
			TelegramEnabled: true,
			TelegramUsers:   []string{"123456", "789012"},
			RequireMention:  true,
			TelegramReact:   true,
		},
	}, map[string]string{
		"api_key":            "sk-or-test-123",
		"telegram_bot_token": "999:ABC-DEF",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	svc.Wait()

	got, err := st.GetAgentInstance(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "running" || svc.Runtime(ctx, a.ID) != "running" {
		t.Fatalf("expected running, got status=%s runtime=%s error=%s", got.Status, svc.Runtime(ctx, a.ID), got.Error)
	}
	if len(host.Specs) != 1 {
		t.Fatalf("expected 1 container spec, got %d", len(host.Specs))
	}
	spec := host.Specs[0]
	if spec.Kind != executor.KindAgent || spec.Image != "nousresearch/hermes-agent:latest" {
		t.Fatalf("unexpected spec: %+v", spec)
	}
	if spec.Env["OPENROUTER_API_KEY"] != "sk-or-test-123" || spec.Env["TELEGRAM_BOT_TOKEN"] != "999:ABC-DEF" {
		t.Fatalf("missing expected env vars: %+v", spec.Env)
	}
	if len(host.execs) != 2 {
		t.Fatalf("expected 2 config sync execs (.env and config.yaml), got %d", len(host.execs))
	}
	if !strings.Contains(host.execs[0].Input, "TELEGRAM_BOT_TOKEN=999:ABC-DEF\n") {
		t.Fatalf("unexpected .env content: %s", host.execs[0].Input)
	}
	if !strings.Contains(host.execs[1].Input, "require_mention: true") {
		t.Fatalf("unexpected config.yaml content: %s", host.execs[1].Input)
	}

	// 2. Update config without re-sending secrets: existing secrets must be preserved.
	cfg := got.Config
	cfg.Model = "google/gemini-2.5-pro"
	if _, err := svc.UpdateConfig(ctx, a.ID, cfg, map[string]string{}, 2, 4096); err != nil {
		t.Fatalf("update config: %v", err)
	}
	svc.Wait()
	last := host.Specs[len(host.Specs)-1]
	if last.Env["OPENROUTER_API_KEY"] != "sk-or-test-123" || last.Env["HERMES_MODEL"] != "google/gemini-2.5-pro" {
		t.Fatalf("secrets or model not preserved on update: %+v", last.Env)
	}

	// 3. Stop and Start
	if _, err := svc.Action(ctx, a.ID, "stop"); err != nil {
		t.Fatalf("stop: %v", err)
	}
	svc.Wait()
	if svc.Runtime(ctx, a.ID) == "running" {
		t.Fatalf("expected agent stopped")
	}
	if _, err := svc.Action(ctx, a.ID, "start"); err != nil {
		t.Fatalf("start: %v", err)
	}
	svc.Wait()
	if svc.Runtime(ctx, a.ID) != "running" {
		t.Fatalf("expected agent running after start")
	}

	// 4. Delete
	if err := svc.Delete(ctx, a.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := st.GetAgentInstance(ctx, a.ID); err != store.ErrNotFound {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

func TestValidateRejectsUnavailableEngine(t *testing.T) {
	err := Validate(store.AgentInstance{
		Name:    "my-claw",
		Engine:  "openclaw",
		Version: "latest",
		Config:  store.AgentConfig{Provider: "openrouter"},
	}, map[string]string{"api_key": "k"}, true)
	if err == nil {
		t.Fatal("expected error for unavailable openclaw engine")
	}
}
