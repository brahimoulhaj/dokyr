-- A database on the private network of its project can be shared too. Whether that network
-- is private is a column of the project, which a CHECK cannot read: setDBInstanceShared and
-- ChangeProjectNetwork look at it. The column is made again because SQLite cannot change
-- the CHECK of one.
ALTER TABLE db_instances ADD COLUMN shared_next INTEGER NOT NULL DEFAULT 0
    CHECK (shared_next IN (0,1) AND (shared_next = 0 OR (swarm_service = 0 AND worker_id = '')));
UPDATE db_instances SET shared_next = shared WHERE shared <> 0;
ALTER TABLE db_instances DROP COLUMN shared;
ALTER TABLE db_instances RENAME COLUMN shared_next TO shared;
