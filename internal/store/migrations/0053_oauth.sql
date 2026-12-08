-- The panel's own OAuth 2.1 authorization server, for MCP clients (Claude, ChatGPT,
-- Cursor…) that sign in through the browser instead of being handed an API token.
--
-- A client is either registered by the client itself (RFC 7591 dynamic registration,
-- id generated here) or known by the URL of its metadata document (Client ID Metadata
-- Documents, id = that https URL, the document cached here).
CREATE TABLE oauth_clients (
    id            TEXT PRIMARY KEY,
    name          TEXT NOT NULL,
    redirect_uris TEXT NOT NULL, -- JSON array of exact redirect URIs
    metadata_url  INTEGER NOT NULL DEFAULT 0 CHECK (metadata_url IN (0, 1)),
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL
);

-- A grant is one user's approval of one client: it holds the current access token and
-- refresh token (hashes only) and outlives their rotation, so the user sees one row per
-- connected app and revokes it once. The scope is "read" or "write": read only answers
-- GET requests; write is everything the user's role may do with an API token.
CREATE TABLE oauth_grants (
    id                  TEXT PRIMARY KEY,
    client_id           TEXT NOT NULL REFERENCES oauth_clients(id) ON DELETE CASCADE,
    user_id             TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    scope               TEXT NOT NULL CHECK (scope IN ('read', 'write')),
    resource            TEXT NOT NULL,
    access_hash         TEXT NOT NULL UNIQUE,
    access_expires_at   TEXT NOT NULL,
    refresh_hash        TEXT NOT NULL UNIQUE,
    prev_refresh_hash   TEXT, -- the refresh token just rotated out: presenting it again revokes the grant
    refresh_expires_at  TEXT NOT NULL,
    last_used_at        TEXT,
    created_at          TEXT NOT NULL,
    updated_at          TEXT NOT NULL
);
CREATE INDEX oauth_grants_user ON oauth_grants(user_id);
CREATE INDEX oauth_grants_client ON oauth_grants(client_id);
CREATE INDEX oauth_grants_prev_refresh ON oauth_grants(prev_refresh_hash);
