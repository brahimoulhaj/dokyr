-- Which resource of another platform an imported app came from, so that importing again
-- finds the same app instead of one that only has the same name. Empty: not imported.
ALTER TABLE apps ADD COLUMN import_source TEXT NOT NULL DEFAULT '';
