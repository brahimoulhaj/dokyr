ALTER TABLE apps ADD COLUMN pending_vpc TEXT;
ALTER TABLE db_instances ADD COLUMN swarm_service INTEGER NOT NULL DEFAULT 0 CHECK (swarm_service IN (0,1) AND (swarm_service=0 OR worker_id=''));
ALTER TABLE db_instances ADD COLUMN require_volume INTEGER NOT NULL DEFAULT 0;
