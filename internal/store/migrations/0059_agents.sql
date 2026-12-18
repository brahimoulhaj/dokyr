-- Managed AI agents (Hermes, OpenClaw, etc.) running as isolated persistent containers
-- outside of projects, scoped to an organisation.
CREATE TABLE agent_instances (
    id            TEXT PRIMARY KEY,
    org_id        TEXT NOT NULL DEFAULT '',
    name          TEXT NOT NULL,
    engine        TEXT NOT NULL,                 -- hermes, openclaw, ...
    version       TEXT NOT NULL,                 -- image tag
    config        TEXT NOT NULL DEFAULT '{}',    -- JSON: non-secret config (provider, model, channels, custom yaml)
    secrets       TEXT NOT NULL DEFAULT '',      -- sealed map[string]string (API keys, bot tokens)
    cpu_limit     REAL NOT NULL DEFAULT 0,
    memory_mb     INTEGER NOT NULL DEFAULT 0,
    desired_state TEXT NOT NULL DEFAULT 'running',
    status        TEXT NOT NULL DEFAULT 'provisioning',
    error         TEXT NOT NULL DEFAULT '',
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL,
    UNIQUE (org_id, name)
);
CREATE INDEX agent_instances_org ON agent_instances(org_id);
