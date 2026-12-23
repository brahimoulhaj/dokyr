-- Track cached input tokens (prompt caching) separately so cost estimates match
-- real provider bills (e.g., Gemini/Anthropic 90-95% cache read discounts).
ALTER TABLE agent_usage ADD COLUMN cached_tokens INTEGER NOT NULL DEFAULT 0;
