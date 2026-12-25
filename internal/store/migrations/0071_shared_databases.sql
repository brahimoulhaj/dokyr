-- A shared database is reachable from the apps of every project of its organisation: its
-- container also joins their networks. Only a container on the manager, on a VPC or
-- isolated, can: not a Swarm service, a worker's or a legacy project network's.
ALTER TABLE db_instances ADD COLUMN shared INTEGER NOT NULL DEFAULT 0
    CHECK (shared IN (0,1) AND (shared = 0 OR (vpc IS NOT NULL AND swarm_service = 0 AND worker_id = '')));
