-- An app that sends mail: the mailbox it sends as and the app password it was given, so
-- disconnecting revokes exactly that password.
CREATE TABLE mail_app_links (
    app_id          TEXT PRIMARY KEY REFERENCES apps(id) ON DELETE CASCADE,
    account_id      TEXT NOT NULL REFERENCES mail_accounts(id) ON DELETE CASCADE,
    app_password_id TEXT NOT NULL,
    created_at      TEXT NOT NULL
);
CREATE INDEX mail_app_links_account ON mail_app_links(account_id);
