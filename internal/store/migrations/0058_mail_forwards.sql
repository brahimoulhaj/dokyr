-- Forwards: addresses that deliver elsewhere (a mailing list on the server), and the
-- domain's catch-all. A forward-only domain has no mailboxes.
ALTER TABLE mail_domains ADD COLUMN forward_only INTEGER NOT NULL DEFAULT 0 CHECK (forward_only IN (0, 1));
ALTER TABLE mail_domains ADD COLUMN catch_all TEXT NOT NULL DEFAULT '';

CREATE TABLE mail_forwards (
    id          TEXT PRIMARY KEY,
    org_id      TEXT NOT NULL DEFAULT '',
    domain_id   TEXT NOT NULL REFERENCES mail_domains(id) ON DELETE RESTRICT,
    local_part  TEXT NOT NULL,                -- hello, of hello@shop.ma
    recipients  TEXT NOT NULL DEFAULT '[]',   -- JSON list of full addresses
    stalwart_id TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL,
    UNIQUE (domain_id, local_part)
);
CREATE INDEX mail_forwards_org ON mail_forwards(org_id);
