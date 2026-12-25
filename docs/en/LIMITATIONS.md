# Known limitations

[Français](../LIMITATIONS.md) · **English**

What LightMail 1.0 does not do, and behaviours worth knowing.

## Not available

- **PostgreSQL**: SQLite only. Data access goes through `internal/store`, but the queries (FTS5, `INDEXED BY`, `json_each`) are SQLite-specific. `LIGHTMAIL_DATABASE_URL=postgres://…` is refused at startup.
- **OAuth2 for Yahoo, Zoho, Fastmail, iCloud**: app passwords only ([why](CUSTOM_IMAP.md#built-in-providers)).
- **Open sign-up and password reset by email**: accounts are created by an administrator.
- **Security keys (WebAuthn)**: two-factor authentication uses TOTP.
- **Filters and sorting rules**.
- **Conversation view in the list**: threads are detected (Message-ID, In-Reply-To, References) and shown in the reader, but the list stays per message.
- **Synced contacts and calendars** (CardDAV/CalDAV): the address book is local, per user, without vCard import or export.
- **Offline mode, PWA, Web Push**: browser notifications only work while a tab is open.
- **S/MIME, PGP**.
- **Configuration import/export**: only exporting a message as EML exists.
- **Sending read receipts automatically**: LightMail can *request* them (`Disposition-Notification-To`), but never sends them, for privacy.

## Behaviours worth knowing

**Gmail**
- Each label is an IMAP folder: a message with several labels shows up in each, and may appear twice in *Starred*.
- "All mail", "Starred" and "Important" are not synchronised by default, to avoid duplicates (can be turned back on per folder).
- *Archive* moves to "All mail", which removes the Inbox label.
- LightMail labels are separate from Gmail labels.

**Synchronisation**
- **QRESYNC** is not used (missing from go-imap v2): deletions made elsewhere are found by comparing UIDs when the message count does not match.
- **Without CONDSTORE**, flag changes made elsewhere arrive within `SYNC_FLAG_REFRESH` (10 min), or at once for the INBOX through IDLE.
- **Without UIDPLUS**, permanent deletion also expunges the folder's other messages marked `\Deleted` (standard IMAP behaviour, as in Thunderbird).

**Labels**
- A label is an IMAP keyword set on the message, on the server. The keyword comes from the name at creation (`Work` → `work`, as in Thunderbird) and never changes: renaming a label does not touch the messages.
- On a server that refuses keywords (Outlook, some Exchange servers), the label is stored in LightMail only.

**Search**
- Local search covers headers, snippets and the body of messages **already opened**.
- *Search on server* (IMAP SEARCH) covers the full content, one folder at a time. `has:attachment` does not exist in IMAP and is applied locally to the results.

**Writing and sending**
- The draft copy on the server does not contain Bcc recipients (kept in the local draft).
- For unknown providers, LightMail checks by Message-ID that a copy is not already in "Sent" before adding one. The *The server stores sent messages itself* option turns this copy off.
- Undo send: 30 s at most.

**Deployment**
- Downloaded bodies and attachments are stored in clear in the volume, and purged after `CACHE_TTL` (30 days) or beyond `CACHE_MAX_MB`. Headers are kept.
- LightMail is served at the root of a domain or subdomain (`https://mail.example.com`), not under a path (`https://example.com/mail`).
- The data directory lock only works on Linux/Unix. Windows is for development only.

## Not checked in real conditions

Real OAuth2 sign-ins, the major providers and the CONDSTORE path were not tested, for lack of credentials or a suitable server. See [Tests and measurements](TESTING.md#not-tested).
