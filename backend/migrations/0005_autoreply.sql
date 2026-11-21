-- Automatic reply (vacation responder), one per account.
CREATE TABLE auto_replies (
    account_id    INTEGER PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    enabled       INTEGER NOT NULL DEFAULT 0,
    start_at      INTEGER NOT NULL DEFAULT 0,   -- unix seconds, 0 = immediately
    end_at        INTEGER NOT NULL DEFAULT 0,   -- unix seconds, 0 = no end
    subject       TEXT NOT NULL DEFAULT '',
    body_html     TEXT NOT NULL DEFAULT '',
    contacts_only INTEGER NOT NULL DEFAULT 0,
    allow_json    TEXT NOT NULL DEFAULT '[]',   -- sender patterns always answered
    deny_json     TEXT NOT NULL DEFAULT '[]',   -- sender patterns never answered
    updated_at    INTEGER NOT NULL
);

-- Senders already answered: one reply per sender within a time window.
CREATE TABLE auto_reply_log (
    account_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    sender     TEXT NOT NULL COLLATE NOCASE,
    sent_at    INTEGER NOT NULL,
    PRIMARY KEY (account_id, sender)
);
