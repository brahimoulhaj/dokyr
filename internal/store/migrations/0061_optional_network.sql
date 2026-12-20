-- Empty means stable. During prepare, Swarm rollouts use both networks.
-- During switch, new workloads use the selected destination exclusively.
ALTER TABLE projects ADD COLUMN network_phase TEXT NOT NULL DEFAULT ''
    CHECK (network_phase IN ('', 'prepare', 'switch'));
