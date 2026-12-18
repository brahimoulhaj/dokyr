package store

import (
	"context"
	"time"

	"panel/internal/id"
)

// AgentUsage is a single proxied LLM request made by a managed agent.
type AgentUsage struct {
	ID           string    `json:"id"`
	OrgID        string    `json:"org_id"`
	AgentID      string    `json:"agent_id"`
	Provider     string    `json:"provider"`
	Model        string    `json:"model"`
	InputTokens  int64     `json:"input_tokens"`
	CachedTokens int64     `json:"cached_tokens"`
	OutputTokens int64     `json:"output_tokens"`
	TotalTokens  int64     `json:"total_tokens"`
	CostUSD      float64   `json:"cost_usd"`
	LatencyMs    int64     `json:"latency_ms"`
	Status       int       `json:"status"`
	CreatedAt    time.Time `json:"created_at"`
}

type AgentUsageModel struct {
	Model        string  `json:"model"`
	Requests     int64   `json:"requests"`
	InputTokens  int64   `json:"input_tokens"`
	CachedTokens int64   `json:"cached_tokens"`
	OutputTokens int64   `json:"output_tokens"`
	TotalTokens  int64   `json:"total_tokens"`
	CostUSD      float64 `json:"cost_usd"`
}

type AgentUsageDay struct {
	Day         string  `json:"day"` // YYYY-MM-DD (UTC)
	Requests    int64   `json:"requests"`
	TotalTokens int64   `json:"total_tokens"`
	CostUSD     float64 `json:"cost_usd"`
}

type AgentUsageSummary struct {
	Range           string            `json:"range"`
	Requests        int64             `json:"requests"`
	InputTokens     int64             `json:"input_tokens"`
	CachedTokens    int64             `json:"cached_tokens"`
	OutputTokens    int64             `json:"output_tokens"`
	TotalTokens     int64             `json:"total_tokens"`
	CostUSD         float64           `json:"cost_usd"`
	TodayCostUSD    float64           `json:"today_cost_usd"`
	MonthCostUSD    float64           `json:"month_cost_usd"`
	BlockedRequests int64             `json:"blocked_requests"`
	ByModel         []AgentUsageModel `json:"by_model"`
	ByDay           []AgentUsageDay   `json:"by_day"`
}

func (s *Store) RecordAgentUsage(ctx context.Context, u AgentUsage) error {
	uid := id.New()
	ts := now()
	if !u.CreatedAt.IsZero() {
		ts = u.CreatedAt.UTC().Format(time.RFC3339Nano)
	}
	if u.TotalTokens == 0 {
		u.TotalTokens = u.InputTokens + u.OutputTokens
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO agent_usage
 (id, org_id, agent_id, provider, model, input_tokens, cached_tokens, output_tokens, total_tokens, cost_usd, latency_ms, status, created_at)
 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		uid, u.OrgID, u.AgentID, u.Provider, u.Model,
		u.InputTokens, u.CachedTokens, u.OutputTokens, u.TotalTokens, u.CostUSD, u.LatencyMs, u.Status, ts)
	return err
}

func (s *Store) AgentSpendSince(ctx context.Context, agentID string, since time.Time) (float64, error) {
	var total float64
	err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(cost_usd), 0) FROM agent_usage WHERE agent_id = ? AND created_at >= ?`,
		agentID, since.UTC().Format(time.RFC3339Nano),
	).Scan(&total)
	return total, err
}

func (s *Store) AgentUsageSummary(ctx context.Context, agentID, rangeLabel string, from time.Time) (AgentUsageSummary, error) {
	out := AgentUsageSummary{
		Range:   rangeLabel,
		ByModel: []AgentUsageModel{},
		ByDay:   []AgentUsageDay{},
	}
	fromStr := from.UTC().Format(time.RFC3339Nano)
	err := s.db.QueryRowContext(ctx, `SELECT
		COALESCE(SUM(CASE WHEN status >= 200 AND status < 300 THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN status >= 200 AND status < 300 THEN input_tokens ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN status >= 200 AND status < 300 THEN cached_tokens ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN status >= 200 AND status < 300 THEN output_tokens ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN status >= 200 AND status < 300 THEN total_tokens ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN status >= 200 AND status < 300 THEN cost_usd ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN status = 429 THEN 1 ELSE 0 END), 0)
	FROM agent_usage WHERE agent_id = ? AND created_at >= ?`, agentID, fromStr).
		Scan(&out.Requests, &out.InputTokens, &out.CachedTokens, &out.OutputTokens, &out.TotalTokens, &out.CostUSD, &out.BlockedRequests)
	if err != nil {
		return out, err
	}

	nowUTC := time.Now().UTC()
	startOfDay := time.Date(nowUTC.Year(), nowUTC.Month(), nowUTC.Day(), 0, 0, 0, 0, time.UTC)
	startOfMonth := time.Date(nowUTC.Year(), nowUTC.Month(), 1, 0, 0, 0, 0, time.UTC)
	if out.TodayCostUSD, err = s.AgentSpendSince(ctx, agentID, startOfDay); err != nil {
		return out, err
	}
	if out.MonthCostUSD, err = s.AgentSpendSince(ctx, agentID, startOfMonth); err != nil {
		return out, err
	}

	rows, err := s.db.QueryContext(ctx, `SELECT
		COALESCE(NULLIF(model, ''), 'unknown') AS m,
		COUNT(*),
		COALESCE(SUM(input_tokens), 0),
		COALESCE(SUM(cached_tokens), 0),
		COALESCE(SUM(output_tokens), 0),
		COALESCE(SUM(total_tokens), 0),
		COALESCE(SUM(cost_usd), 0)
	FROM agent_usage
	WHERE agent_id = ? AND created_at >= ? AND status >= 200 AND status < 300
	GROUP BY m
	ORDER BY SUM(cost_usd) DESC, SUM(total_tokens) DESC`, agentID, fromStr)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var m AgentUsageModel
		if err := rows.Scan(&m.Model, &m.Requests, &m.InputTokens, &m.CachedTokens, &m.OutputTokens, &m.TotalTokens, &m.CostUSD); err != nil {
			return out, err
		}
		out.ByModel = append(out.ByModel, m)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}

	dayRows, err := s.db.QueryContext(ctx, `SELECT
		substr(created_at, 1, 10) AS d,
		COUNT(*),
		COALESCE(SUM(total_tokens), 0),
		COALESCE(SUM(cost_usd), 0)
	FROM agent_usage
	WHERE agent_id = ? AND created_at >= ? AND status >= 200 AND status < 300
	GROUP BY d
	ORDER BY d ASC`, agentID, fromStr)
	if err != nil {
		return out, err
	}
	defer dayRows.Close()
	for dayRows.Next() {
		var d AgentUsageDay
		if err := dayRows.Scan(&d.Day, &d.Requests, &d.TotalTokens, &d.CostUSD); err != nil {
			return out, err
		}
		out.ByDay = append(out.ByDay, d)
	}
	return out, dayRows.Err()
}
