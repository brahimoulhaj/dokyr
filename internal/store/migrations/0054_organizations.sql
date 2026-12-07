-- Organisations: the panel can be shared by several customers, each seeing only its own
-- projects, apps, databases, routes and settings (docs/design/multi-tenant.md).
--
-- An install from before this migration becomes one organisation, holding everything,
-- with every user a member under the role they had. Nothing changes for it.
CREATE TABLE organizations (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    slug       TEXT NOT NULL UNIQUE,
    status     TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended')),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

-- The role a user has in an organisation. users.role is no longer read for access.
CREATE TABLE org_members (
    org_id     TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role       TEXT NOT NULL CHECK (role IN ('owner', 'admin', 'maintainer')),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (org_id, user_id)
);
CREATE INDEX org_members_user ON org_members(user_id);

-- Platform admins run the server: host terminal, cron jobs, updates, panel backups, every
-- organisation. On an install from before, the owner.
ALTER TABLE users ADD COLUMN platform_admin INTEGER NOT NULL DEFAULT 0 CHECK (platform_admin IN (0, 1));

-- What an organisation owns directly. Everything else (apps, deployments, databases,
-- routes, health checks, backups, …) is reached through its project.
ALTER TABLE projects ADD COLUMN org_id TEXT NOT NULL DEFAULT '';
ALTER TABLE registries ADD COLUMN org_id TEXT NOT NULL DEFAULT '';
ALTER TABLE git_sources ADD COLUMN org_id TEXT NOT NULL DEFAULT '';
ALTER TABLE s3_connections ADD COLUMN org_id TEXT NOT NULL DEFAULT '';
ALTER TABLE notification_channels ADD COLUMN org_id TEXT NOT NULL DEFAULT '';
ALTER TABLE redirects ADD COLUMN org_id TEXT NOT NULL DEFAULT '';
ALTER TABLE api_tokens ADD COLUMN org_id TEXT NOT NULL DEFAULT '';
ALTER TABLE oauth_grants ADD COLUMN org_id TEXT NOT NULL DEFAULT '';
-- A volume backup outlives its app (app_id is set to NULL), so it keeps its organisation.
ALTER TABLE volume_backups ADD COLUMN org_id TEXT NOT NULL DEFAULT '';
-- '' for what happens on the server itself (platform events).
ALTER TABLE events ADD COLUMN org_id TEXT NOT NULL DEFAULT '';

CREATE INDEX projects_org ON projects(org_id);
CREATE INDEX registries_org ON registries(org_id);
CREATE INDEX git_sources_org ON git_sources(org_id);
CREATE INDEX s3_connections_org ON s3_connections(org_id);
CREATE INDEX notification_channels_org ON notification_channels(org_id);
CREATE INDEX redirects_org ON redirects(org_id);
CREATE INDEX api_tokens_org ON api_tokens(org_id);
CREATE INDEX oauth_grants_org ON oauth_grants(org_id);
CREATE INDEX volume_backups_org ON volume_backups(org_id);
CREATE INDEX events_org ON events(org_id, id);

-- The organisation of an existing install, always present: the one a single-company
-- panel keeps using. Its id sorts first.
INSERT INTO organizations (id, name, slug, created_at, updated_at)
VALUES ('00000000000000000000000000', 'Default', 'default',
        strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), strftime('%Y-%m-%dT%H:%M:%SZ', 'now'));

INSERT INTO org_members (org_id, user_id, role, created_at, updated_at)
SELECT '00000000000000000000000000', id, role, created_at, updated_at FROM users
WHERE role IN ('owner', 'admin', 'maintainer');

UPDATE users SET platform_admin = 1 WHERE role = 'owner';

UPDATE projects SET org_id = '00000000000000000000000000';
UPDATE registries SET org_id = '00000000000000000000000000';
UPDATE git_sources SET org_id = '00000000000000000000000000';
UPDATE s3_connections SET org_id = '00000000000000000000000000';
UPDATE notification_channels SET org_id = '00000000000000000000000000';
UPDATE redirects SET org_id = '00000000000000000000000000';
UPDATE api_tokens SET org_id = '00000000000000000000000000';
UPDATE oauth_grants SET org_id = '00000000000000000000000000';
UPDATE volume_backups SET org_id = '00000000000000000000000000';
UPDATE events SET org_id = '00000000000000000000000000';

-- An invite is to one organisation: the same email may be invited to two of them, and one
-- organisation's invite must never replace another's. Rebuilt for the new unique key.
CREATE TABLE user_invites_new (
    id         TEXT PRIMARY KEY,
    org_id     TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    email      TEXT NOT NULL COLLATE NOCASE,
    role       TEXT NOT NULL,
    token_hash TEXT NOT NULL UNIQUE,
    invited_by TEXT REFERENCES users(id) ON DELETE SET NULL,
    expires_at TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    UNIQUE (org_id, email)
);
INSERT INTO user_invites_new (id, org_id, email, role, token_hash, invited_by, expires_at, created_at, updated_at)
SELECT id, '00000000000000000000000000', email, role, token_hash, invited_by, expires_at, created_at, updated_at FROM user_invites;
DROP TABLE user_invites;
ALTER TABLE user_invites_new RENAME TO user_invites;
