-- Redis joins the managed engines. The check on engine cannot be changed in place, and
-- rebuilding the table would delete the rows that reference it (backup policies, users):
-- a new column takes over, since dropping a column drops its own check with it.
ALTER TABLE db_instances ADD COLUMN engine_new TEXT NOT NULL DEFAULT 'postgres' CHECK (engine_new IN ('postgres', 'mariadb', 'redis'));
UPDATE db_instances SET engine_new = engine;
ALTER TABLE db_instances DROP COLUMN engine;
ALTER TABLE db_instances RENAME COLUMN engine_new TO engine;
