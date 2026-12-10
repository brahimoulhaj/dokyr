-- Mail on the panel's own mail server (Stalwart). The server itself is a setting
-- (mail_server); the panel keeps which organisation owns each domain and mailbox, and the
-- server's id for it; the mail is on the server.
CREATE TABLE mail_domains (
    id          TEXT PRIMARY KEY,
    org_id      TEXT NOT NULL DEFAULT '',
    name        TEXT NOT NULL UNIQUE,          -- shop.ma, lowercase
    stalwart_id TEXT NOT NULL DEFAULT '',
    verified_at TEXT NOT NULL DEFAULT '',      -- ownership proven (multi-tenant panels)
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);
CREATE INDEX mail_domains_org ON mail_domains(org_id);

CREATE TABLE mail_accounts (
    id           TEXT PRIMARY KEY,
    org_id       TEXT NOT NULL DEFAULT '',
    domain_id    TEXT NOT NULL REFERENCES mail_domains(id) ON DELETE RESTRICT,
    local_part   TEXT NOT NULL,                -- anna, of anna@shop.ma
    display_name TEXT NOT NULL DEFAULT '',
    kind         TEXT NOT NULL DEFAULT 'person', -- person, or app: an app's sending account
    quota_mb     INTEGER NOT NULL DEFAULT 0,   -- 0 = no limit
    aliases      TEXT NOT NULL DEFAULT '[]',   -- JSON list of other local parts on the domain
    stalwart_id  TEXT NOT NULL DEFAULT '',
    app_id       TEXT NOT NULL DEFAULT '',     -- kind app: the app it sends for
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL,
    UNIQUE (domain_id, local_part)
);
CREATE INDEX mail_accounts_org ON mail_accounts(org_id);
