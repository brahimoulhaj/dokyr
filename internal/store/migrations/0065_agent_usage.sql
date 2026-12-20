-- LLM token and cost usage recorded by Dokyr's internal agent LLM proxy.
-- Engine-agnostic: works identically for Hermes, OpenClaw, and future engines.
CREATE TABLE agent_usage (
    id            TEXT PRIMARY KEY,
    org_id        TEXT NOT NULL DEFAULT '',
    agent_id      TEXT NOT NULL REFERENCES agent_instances(id) ON DELETE CASCADE,
    provider      TEXT NOT NULL,
    model         TEXT NOT NULL DEFAULT '',
    input_tokens  INTEGER NOT NULL DEFAULT 0,
    output_tokens INTEGER NOT NULL DEFAULT 0,
    total_tokens  INTEGER NOT NULL DEFAULT 0,
    cost_usd      REAL NOT NULL DEFAULT 0,
    latency_ms    INTEGER NOT NULL DEFAULT 0,
    status        INTEGER NOT NULL DEFAULT 200,
    created_at    TEXT NOT NULL
);
CREATE INDEX agent_usage_agent_time ON agent_usage(agent_id, created_at);
CREATE INDEX agent_usage_org_time ON agent_usage(org_id, created_at);
