-- Labels: named, coloured tags that each user puts on messages.
-- A message carries a label as an IMAP keyword stored on the mail server
-- (messages.keywords), so other clients see it too. This table only holds
-- the name and colour shown for each keyword.
CREATE TABLE labels (
    id         INTEGER PRIMARY KEY,
    user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    color      TEXT NOT NULL,             -- #rrggbb
    keyword    TEXT NOT NULL,             -- IMAP keyword, never changed after creation
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);
CREATE UNIQUE INDEX labels_user_name    ON labels(user_id, name COLLATE NOCASE);
CREATE UNIQUE INDEX labels_user_keyword ON labels(user_id, keyword COLLATE NOCASE);
