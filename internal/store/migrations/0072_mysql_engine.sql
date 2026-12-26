-- MySQL joins the managed engines. The check on engine is replaced as in 0069: a new column
-- takes over, since the check cannot be changed in place and other rows reference the table.
ALTER TABLE db_instances ADD COLUMN engine_new TEXT NOT NULL DEFAULT 'postgres' CHECK (engine_new IN ('postgres', 'mariadb', 'redis', 'mysql'));
UPDATE db_instances SET engine_new = engine;
ALTER TABLE db_instances DROP COLUMN engine;
ALTER TABLE db_instances RENAME COLUMN engine_new TO engine;
