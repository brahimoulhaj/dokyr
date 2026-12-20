-- NULL preserves pre-upgrade network membership. Empty means isolated.
ALTER TABLE apps ADD COLUMN vpc TEXT;
ALTER TABLE db_instances ADD COLUMN vpc TEXT;
