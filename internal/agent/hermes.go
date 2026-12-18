package agent

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"panel/internal/executor"
	"panel/internal/store"
)

type hermes struct{}

func (hermes) Spec(a store.AgentInstance, secrets map[string]string, proxyBaseURL string) executor.ContainerSpec {
	env := hermesEnv(a, secrets, proxyBaseURL)
	spec := executor.ContainerSpec{
		Image:   "nousresearch/hermes-agent:" + a.Version,
		Command: []string{"gateway", "run"},
		Env:     env,
		Mounts: []executor.Mount{
			{Volume: VolumeName(a.ID), Target: "/opt/data"},
		},
	}
	if strings.TrimSpace(proxyBaseURL) != "" {
		spec.ExtraHosts = []string{"host.docker.internal:host-gateway"}
	}
	return spec
}

func hermesEnv(a store.AgentInstance, secrets map[string]string, proxyBaseURL string) map[string]string {
	cfg := a.Config
	env := map[string]string{
		"HERMES_UID": "1000",
		"HERMES_GID": "1000",
	}
	for k, v := range ProxyEnv(proxyBaseURL, a, secrets) {
		env[k] = v
	}
	if m := strings.TrimSpace(cfg.Model); m != "" {
		env["HERMES_MODEL"] = m
	}
	if cfg.TelegramEnabled {
		if tok := strings.TrimSpace(secrets["telegram_bot_token"]); tok != "" {
			env["TELEGRAM_BOT_TOKEN"] = tok
		}
		if users := cleanList(cfg.TelegramUsers); len(users) > 0 {
			env["TELEGRAM_ALLOWED_USERS"] = strings.Join(users, ",")
		}
		if cfg.TelegramReact {
			env["TELEGRAM_REACTIONS"] = "true"
		}
	}
	if cfg.DiscordEnabled {
		if tok := strings.TrimSpace(secrets["discord_bot_token"]); tok != "" {
			env["DISCORD_BOT_TOKEN"] = tok
		}
	}
	if cfg.SlackEnabled {
		if tok := strings.TrimSpace(secrets["slack_bot_token"]); tok != "" {
			env["SLACK_BOT_TOKEN"] = tok
		}
		if appTok := strings.TrimSpace(secrets["slack_app_token"]); appTok != "" {
			env["SLACK_APP_TOKEN"] = appTok
		}
	}
	return env
}

// SyncFiles writes /opt/data/.env and /opt/data/config.yaml inside the Hermes container
// via stdin (so secrets never appear in process arguments).
func (hermes) SyncFiles(ctx context.Context, ex executor.CommandExecutor, cid string, a store.AgentInstance, secrets map[string]string, proxyBaseURL string) error {
	envContent := formatDotEnv(hermesEnv(a, secrets, proxyBaseURL))
	if err := ex.Exec(ctx, cid, executor.Command{
		Args:  []string{"sh", "-c", "mkdir -p /opt/data && cat > /opt/data/.env && chmod 600 /opt/data/.env"},
		Input: envContent,
	}); err != nil {
		return fmt.Errorf("write hermes .env: %w", err)
	}
	yamlContent := formatHermesYAML(a, proxyBaseURL)
	if err := ex.Exec(ctx, cid, executor.Command{
		Args:  []string{"sh", "-c", "mkdir -p /opt/data && cat > /opt/data/config.yaml"},
		Input: yamlContent,
	}); err != nil {
		return fmt.Errorf("write hermes config.yaml: %w", err)
	}
	return nil
}

func formatDotEnv(env map[string]string) string {
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("# Managed by Dokyr — edit from the Agent Configuration tab.\n")
	for _, k := range keys {
		// Unquoted values: Telegram tokens contain colons and some parsers mishandle quotes.
		v := strings.ReplaceAll(env[k], "\n", "")
		v = strings.ReplaceAll(v, "\r", "")
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(v)
		b.WriteByte('\n')
	}
	return b.String()
}

func formatHermesYAML(a store.AgentInstance, proxyBaseURL string) string {
	cfg := a.Config
	var b strings.Builder
	b.WriteString("# Managed by Dokyr — edit from the Agent Configuration tab.\n")
	modelBase := ProxyModelBaseURL(proxyBaseURL, a.ID, cfg.Provider)
	provider := cfg.Provider
	if provider == "" {
		provider = "openrouter"
	}
	b.WriteString("model:\n")
	b.WriteString("  provider: " + yamlQuote(provider) + "\n")
	if m := strings.TrimSpace(cfg.Model); m != "" {
		b.WriteString("  default: " + yamlQuote(m) + "\n")
	}
	if modelBase != "" {
		b.WriteString("  base_url: " + yamlQuote(modelBase) + "\n")
	} else if provider == "custom" && strings.TrimSpace(cfg.BaseURL) != "" {
		b.WriteString("  base_url: " + yamlQuote(strings.TrimSpace(cfg.BaseURL)) + "\n")
	}
	if cfg.TelegramEnabled {
		b.WriteString("messaging:\n")
		b.WriteString("  telegram:\n")
		if cfg.RequireMention {
			b.WriteString("    require_mention: true\n")
		} else {
			b.WriteString("    require_mention: false\n")
		}
	}
	if extra := strings.TrimSpace(cfg.ExtraYAML); extra != "" {
		b.WriteString("\n# Custom overrides\n")
		b.WriteString(extra)
		if !strings.HasSuffix(extra, "\n") {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func yamlQuote(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}

func cleanList(in []string) []string {
	var out []string
	for _, s := range in {
		if v := strings.TrimSpace(s); v != "" {
			out = append(out, v)
		}
	}
	return out
}
