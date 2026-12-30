-- A read-only role (viewer), several owners in an organisation of which one is the
-- original, and members limited to some projects.
CREATE TABLE org_members_new (
    org_id         TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    user_id        TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role           TEXT NOT NULL CHECK (role IN ('owner', 'admin', 'maintainer', 'viewer')),
    -- The owner nobody else can change or remove: one per organisation.
    original_owner INTEGER NOT NULL DEFAULT 0 CHECK (original_owner IN (0, 1) AND (original_owner = 0 OR role = 'owner')),
    -- 0: only the projects in member_projects. Owners and admins always see everything.
    all_projects   INTEGER NOT NULL DEFAULT 1 CHECK (all_projects IN (0, 1) AND (all_projects = 1 OR role IN ('maintainer', 'viewer'))),
    created_at     TEXT NOT NULL,
    updated_at     TEXT NOT NULL,
    PRIMARY KEY (org_id, user_id)
);

-- The original owner is the oldest account that is one today.
INSERT INTO org_members_new (org_id, user_id, role, original_owner, created_at, updated_at)
SELECT m.org_id, m.user_id, m.role,
       m.role = 'owner' AND m.user_id = (SELECT MIN(o.user_id) FROM org_members o WHERE o.org_id = m.org_id AND o.role = 'owner'),
       m.created_at, m.updated_at
FROM org_members m;

DROP TABLE org_members;
ALTER TABLE org_members_new RENAME TO org_members;
CREATE INDEX org_members_user ON org_members(user_id);
CREATE UNIQUE INDEX org_members_original_owner ON org_members(org_id) WHERE original_owner = 1;

CREATE TABLE member_projects (
    org_id     TEXT NOT NULL,
    user_id    TEXT NOT NULL,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    PRIMARY KEY (org_id, user_id, project_id),
    FOREIGN KEY (org_id, user_id) REFERENCES org_members(org_id, user_id) ON DELETE CASCADE
);
CREATE INDEX member_projects_project ON member_projects(project_id);

-- An invite carries the same choice; project_ids is a JSON array.
ALTER TABLE user_invites ADD COLUMN all_projects INTEGER NOT NULL DEFAULT 1 CHECK (all_projects IN (0, 1));
ALTER TABLE user_invites ADD COLUMN project_ids TEXT NOT NULL DEFAULT '[]';

-- Running the server goes with owning the default organisation. The flag stayed with the
-- first account when ownership moved on, even after that account was removed. An account
-- removed that way is deleted now, as removing it would have done without the flag.
UPDATE users SET platform_admin = EXISTS (SELECT 1 FROM org_members m
    WHERE m.user_id = users.id AND m.org_id = '00000000000000000000000000' AND m.role = 'owner')
WHERE EXISTS (SELECT 1 FROM org_members m WHERE m.org_id = '00000000000000000000000000' AND m.role = 'owner');
DELETE FROM users WHERE platform_admin = 0 AND NOT EXISTS (SELECT 1 FROM org_members m WHERE m.user_id = users.id);
