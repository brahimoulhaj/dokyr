-- The newest commit of a Git app's branch the panel has dealt with: built, or reported by a
-- push. A branch found on another commit was pushed since. Empty: not known yet.
ALTER TABLE apps ADD COLUMN branch_commit TEXT NOT NULL DEFAULT '';
