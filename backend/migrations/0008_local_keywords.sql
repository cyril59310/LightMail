-- Labels put on messages of a server that cannot store IMAP keywords
-- (Outlook / Microsoft 365) are kept here, in LightMail only. Synchronisation
-- never writes this column, unlike messages.keywords (the server's keywords).
ALTER TABLE messages ADD COLUMN local_keywords TEXT NOT NULL DEFAULT '';
