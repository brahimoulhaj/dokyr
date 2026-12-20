-- Existing workloads may depend on shared DNS names, including across projects.
-- Keep the entire project together even on subsequent redeploys.
ALTER TABLE projects ADD COLUMN private_network INTEGER NOT NULL DEFAULT 1 CHECK (private_network IN (0,1));
UPDATE projects SET private_network = 0
WHERE id IN (SELECT project_id FROM apps UNION SELECT project_id FROM db_instances);
