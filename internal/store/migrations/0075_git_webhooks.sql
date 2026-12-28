-- The push webhooks the panel made in the repositories of a GitLab connection: one per
-- repository, whatever the number of apps on it. hook_id is GitLab's (0: not made yet), secret
-- what GitLab sends along with each push, encrypted. updated_at is the last attempt.
CREATE TABLE git_webhooks (
    id               TEXT PRIMARY KEY,
    git_source_id    TEXT NOT NULL REFERENCES git_sources(id) ON DELETE CASCADE,
    repository       TEXT NOT NULL COLLATE NOCASE,
    hook_id          INTEGER NOT NULL DEFAULT 0,
    url              TEXT NOT NULL DEFAULT '',
    secret           TEXT NOT NULL,
    error            TEXT NOT NULL DEFAULT '',
    last_delivery_at TEXT,
    created_at       TEXT NOT NULL,
    updated_at       TEXT NOT NULL,
    UNIQUE (git_source_id, repository)
);
