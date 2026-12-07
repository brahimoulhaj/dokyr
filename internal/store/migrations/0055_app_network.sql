-- What an app shows outside the proxy: ports it publishes on the server (a mail server's
-- SMTP, a database reached from outside) and extra names it answers to on the shared
-- network (the names an app moved from another platform is still called by).
ALTER TABLE apps ADD COLUMN published_ports TEXT NOT NULL DEFAULT '[]'; -- JSON list of AppPort
ALTER TABLE apps ADD COLUMN aliases TEXT NOT NULL DEFAULT '[]';         -- JSON list of host names
