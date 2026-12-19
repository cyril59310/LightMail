-- A protected label keeps the messages that carry it out of bulk deletions:
-- "delete all" and deleting several selected messages skip them.
ALTER TABLE labels ADD COLUMN protected INTEGER NOT NULL DEFAULT 0;
