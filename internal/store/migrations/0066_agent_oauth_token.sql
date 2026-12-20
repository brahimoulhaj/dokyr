-- Fixed, unguessable per-agent OAuth callback token so remote browsers (phone, Telegram,
-- Teams) can complete OAuth redirects without a Dokyr session cookie.
ALTER TABLE agent_instances ADD COLUMN oauth_token TEXT NOT NULL DEFAULT '';
CREATE INDEX agent_instances_oauth_token ON agent_instances(oauth_token);
