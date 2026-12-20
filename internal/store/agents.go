package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"panel/internal/id"
)

// AgentConfig holds non-secret structured settings for a managed AI agent.
// API keys and bot tokens live separately in the encrypted secrets column.
type AgentConfig struct {
	Provider         string   `json:"provider"`                   // openrouter, openai, anthropic, gemini, custom
	Model            string   `json:"model,omitempty"`            // optional default model override
	BaseURL          string   `json:"base_url,omitempty"`         // for custom OpenAI-compatible endpoints
	TelegramEnabled  bool     `json:"telegram_enabled,omitempty"` // enable Telegram bot channel
	TelegramUsers    []string `json:"telegram_users,omitempty"`   // allowed Telegram user IDs
	RequireMention   bool     `json:"require_mention,omitempty"`  // require @mention in group chats
	TelegramReact    bool     `json:"telegram_reactions,omitempty"`
	DiscordEnabled   bool     `json:"discord_enabled,omitempty"`    // enable Discord bot channel
	SlackEnabled     bool     `json:"slack_enabled,omitempty"`      // enable Slack bot channel
	ExtraYAML        string   `json:"extra_yaml,omitempty"`         // optional custom config.yaml snippet
	DailyBudgetUSD   float64  `json:"daily_budget_usd,omitempty"`   // 0 = unlimited
	MonthlyBudgetUSD float64  `json:"monthly_budget_usd,omitempty"` // 0 = unlimited
	StopOnBudget     bool     `json:"stop_on_budget,omitempty"`     // auto-stop container if budget is exceeded
}

// AgentInstance is one managed AI agent container, isolated from projects and scoped to an org.
// Secrets are stored encrypted and never returned in this struct.
type AgentInstance struct {
	ID           string      `json:"id"`
	OrgID        string      `json:"org_id"`
	Name         string      `json:"name"`
	Engine       string      `json:"engine"`
	Version      string      `json:"version"`
	Config       AgentConfig `json:"config"`
	CPULimit     float64     `json:"cpu_limit"`
	MemoryMB     int64       `json:"memory_mb"`
	DesiredState string      `json:"desired_state"`
	Status       string      `json:"status"`
	Error        string      `json:"error"`
	OAuthToken   string      `json:"-"` // never serialized raw; exposed via oauth_callback_url in API
	CreatedAt    time.Time   `json:"created_at"`
	UpdatedAt    time.Time   `json:"updated_at"`
}

const agentInstanceCols = `id, org_id, name, engine, version, config,
 cpu_limit, memory_mb, desired_state, status, error, oauth_token, created_at, updated_at`

func scanAgentInstance(row scanner) (AgentInstance, error) {
	var a AgentInstance
	var cfgJSON, created, updated string
	err := row.Scan(&a.ID, &a.OrgID, &a.Name, &a.Engine, &a.Version, &cfgJSON,
		&a.CPULimit, &a.MemoryMB, &a.DesiredState, &a.Status, &a.Error, &a.OAuthToken, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	if err != nil {
		return a, err
	}
	if cfgJSON != "" {
		_ = json.Unmarshal([]byte(cfgJSON), &a.Config)
	}
	a.CreatedAt, a.UpdatedAt = parseTime(created), parseTime(updated)
	return a, nil
}

func (s *Store) CreateAgentInstance(ctx context.Context, in AgentInstance, secrets map[string]string) (AgentInstance, error) {
	if secrets == nil {
		secrets = map[string]string{}
	}
	sealed, err := s.sealEnvironment(secrets)
	if err != nil {
		return AgentInstance{}, err
	}
	cfgBytes, err := json.Marshal(in.Config)
	if err != nil {
		return AgentInstance{}, err
	}
	aid, ts, org := id.New(), now(), ownerOrg(ctx)
	_, err = s.db.ExecContext(ctx, `INSERT INTO agent_instances
 (id, org_id, name, engine, version, config, secrets, cpu_limit, memory_mb, oauth_token, created_at, updated_at)
 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		aid, org, in.Name, in.Engine, in.Version, string(cfgBytes), sealed, in.CPULimit, in.MemoryMB, in.OAuthToken, ts, ts)
	if err != nil {
		return AgentInstance{}, conflict(err)
	}
	return s.GetAgentInstance(ctx, aid)
}

func (s *Store) GetAgentInstance(ctx context.Context, aid string) (AgentInstance, error) {
	return scanAgentInstance(s.db.QueryRowContext(ctx, `SELECT `+agentInstanceCols+` FROM agent_instances WHERE id = ?`, aid))
}

func (s *Store) GetAgentByOAuthToken(ctx context.Context, token string) (AgentInstance, error) {
	if token == "" {
		return AgentInstance{}, ErrNotFound
	}
	return scanAgentInstance(s.db.QueryRowContext(ctx, `SELECT `+agentInstanceCols+` FROM agent_instances WHERE oauth_token = ?`, token))
}

func (s *Store) SetAgentOAuthToken(ctx context.Context, aid, token string) error {
	return affected(s.db.ExecContext(ctx, `UPDATE agent_instances SET oauth_token = ?, updated_at = ? WHERE id = ?`, token, now(), aid))
}

func (s *Store) ListAgentInstances(ctx context.Context) ([]AgentInstance, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+agentInstanceCols+` FROM agent_instances WHERE (? = '' OR org_id = ?) ORDER BY name, id`, inOrg(ctx)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentInstance{}
	for rows.Next() {
		a, err := scanAgentInstance(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) AgentInstanceSecrets(ctx context.Context, aid string) (map[string]string, error) {
	var sealed string
	err := s.db.QueryRowContext(ctx, `SELECT secrets FROM agent_instances WHERE id = ?`, aid).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if sealed == "" {
		return map[string]string{}, nil
	}
	return s.openEnvironment(sealed)
}

func (s *Store) UpdateAgentInstance(ctx context.Context, aid string, cfg AgentConfig, secrets map[string]string, cpu float64, memoryMB int64) (AgentInstance, error) {
	cfgBytes, err := json.Marshal(cfg)
	if err != nil {
		return AgentInstance{}, err
	}
	if secrets != nil {
		sealed, err := s.sealEnvironment(secrets)
		if err != nil {
			return AgentInstance{}, err
		}
		err = affected(s.db.ExecContext(ctx, `UPDATE agent_instances
 SET config = ?, secrets = ?, cpu_limit = ?, memory_mb = ?, updated_at = ? WHERE id = ?`,
			string(cfgBytes), sealed, cpu, memoryMB, now(), aid))
		if err != nil {
			return AgentInstance{}, err
		}
	} else {
		err = affected(s.db.ExecContext(ctx, `UPDATE agent_instances
 SET config = ?, cpu_limit = ?, memory_mb = ?, updated_at = ? WHERE id = ?`,
			string(cfgBytes), cpu, memoryMB, now(), aid))
		if err != nil {
			return AgentInstance{}, err
		}
	}
	return s.GetAgentInstance(ctx, aid)
}

func (s *Store) SetAgentInstanceState(ctx context.Context, aid, desired, status, reason string) error {
	return affected(s.db.ExecContext(ctx, `UPDATE agent_instances SET desired_state = ?, status = ?, error = ?, updated_at = ? WHERE id = ?`,
		desired, status, reason, now(), aid))
}

func (s *Store) DeleteAgentInstance(ctx context.Context, aid string) error {
	return affected(s.db.ExecContext(ctx, `DELETE FROM agent_instances WHERE id = ?`, aid))
}
