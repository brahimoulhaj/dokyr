-- The port of the app was not given: its next deployment takes the one its image declares
-- (EXPOSE) and clears this. Until then port holds the default, 80.
ALTER TABLE apps ADD COLUMN port_auto INTEGER NOT NULL DEFAULT 0 CHECK (port_auto IN (0, 1));
