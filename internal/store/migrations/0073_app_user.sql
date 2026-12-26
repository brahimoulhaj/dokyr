-- Who the app's process runs as in its container, and the groups it is in besides that
-- user's own (a JSON list), as Docker takes them. Empty: as the image says.
ALTER TABLE apps ADD COLUMN run_as TEXT NOT NULL DEFAULT '';
ALTER TABLE apps ADD COLUMN extra_groups TEXT NOT NULL DEFAULT '[]';
