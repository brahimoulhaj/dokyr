-- Empty worker IDs keep existing instances on the original host.
ALTER TABLE db_instances ADD COLUMN worker_id TEXT NOT NULL DEFAULT '';

-- Retain the location even when a mount is temporarily removed.
CREATE TABLE volume_homes (
    volume TEXT PRIMARY KEY,
    home TEXT NOT NULL
);

INSERT OR IGNORE INTO volume_homes (volume, home)
SELECT json_extract(m.value,'$.source'), 'manager' FROM apps a, json_each(a.mounts) m
WHERE a.current_deployment_id IS NOT NULL AND json_extract(m.value,'$.type')='volume';
