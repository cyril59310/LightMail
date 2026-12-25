# Architecture

[Français](../ARCHITECTURE.md) · **English**

How LightMail is built: components, technical choices, data, synchronisation and sending.

## Overview

```mermaid
flowchart LR
  B[Browser<br/>React SPA] -- HTTPS REST + SSE --> P[Reverse proxy<br/>Caddy / nginx]
  P --> L
  subgraph L[LightMail container: one Go binary]
    API[api<br/>REST /api/v1, SSE, static files] --> AUTH[auth<br/>sessions, CSRF, Argon2id, TOTP]
    API --> SYNC[syncer<br/>one worker per account]
    API --> OUT[outbox<br/>send queue]
    SYNC --> IMAP[imapx]
    OUT --> SMTP[smtpx]
    IMAP & SMTP --> NET[netx<br/>verified TLS, timeouts, address filter]
    SYNC & OUT & API --> ST[(store<br/>SQLite WAL + FTS5)]
    OUT & SYNC --> BL[(blobs<br/>files by SHA-256)]
    SYNC & OUT --> ACC[accounts<br/>credentials] --> OA[oauth<br/>PKCE, tokens]
    ACC --> CR[crypto<br/>AES-256-GCM]
  end
  IMAP -- IMAPS / STARTTLS --> MS[(Mail servers)]
  SMTP -- SMTPS / STARTTLS --> MS
  OA -- HTTPS --> IDP[Google / Microsoft]
```

| Package (`backend/internal/`) | Role |
|---|---|
| `config` | Environment variables, `*_FILE` variants, validation |
| `logging` | JSON logs (slog), masking of sensitive values |
| `crypto` | AES-256-GCM keyring: key id, field-bound context, rotation |
| `store` | SQLite (one writer pool, one reader pool), embedded migrations, queries |
| `auth` | Users, Argon2id, sessions, two-factor authentication, brute-force protection |
| `providers` | Settings of known providers (servers, authentication methods, OAuth) |
| `autoconfig` | Settings discovery for an address, as Thunderbird does (domain file, ISPDB, MX, SRV) |
| `oauth` | Authorization Code + PKCE, callback checks, coordinated refresh |
| `accounts` | Credentials (password or fresh token), connections, tests |
| `mailauth` | Credentials handed to the IMAP and SMTP adapters |
| `netx` | Shared network policy: verified TLS, extra CA, timeouts, address filter |
| `imapx` / `smtpx` | Protocol adapters (go-imap v2, go-smtp) |
| `mime` | BODYSTRUCTURE, decoding, snippets, MIME composition, HTML sanitising |
| `syncer` | Synchronisation, connection pool, IDLE, message actions |
| `outbox` | Persistent send queue, undo, scheduled send, retries, ambiguous sends |
| `autoreply` | Automatic replies: period, allow and deny lists of senders, one reply per sender per interval, mailing lists and automated messages skipped (RFC 3834) |
| `search` | Search operators → SQL/FTS5 or IMAP SEARCH |
| `events` | Real time (SSE), notifications, webhook |
| `blobs` | Content-addressed storage: attachments, uploads, outgoing messages |
| `backup` | Backup, check, restore, data directory lock |
| `legal` | Public pages `/about`, `/privacy`, `/terms` |
| `metrics` | Prometheus metrics, no dependency |
| `api` | REST routes, security middlewares, OpenAPI |
| `web` | Built interface, embedded in the binary |

## Technical choices

| Choice | Reason |
|---|---|
| **Go**, static binary without CGO | Small footprint, trivial amd64/arm64 cross-compilation, ~34 MB distroless image |
| **Pure-Go SQLite** (`modernc.org/sqlite`) in WAL mode | No external service, no CGO, concurrent reads. A single writer on the Go side, to avoid `SQLITE_BUSY` |
| **FTS5** *contentless-delete* | Full-text search without duplicating the text |
| **go-imap v2** | The only maintained Go library with CONDSTORE, MOVE, UIDPLUS, IDLE, ESEARCH. Its in-memory server is used for tests |
| **Server-Sent Events** rather than WebSocket | Server → client is enough, goes through proxies, native reconnection |
| **React + Vite**, without state or component libraries | Light interface, home-made virtualised list (only visible rows are rendered) |
| **bluemonday** + post-processing + CSP + sandbox iframe | Defence in depth for email HTML ([Security](SECURITY.md#email-content)) |

## Data (SQLite)

Every business table is attached to `users`: each user only sees their own data.

- `accounts`: server settings, **encrypted** secrets (`password_enc`, `oauth_access_enc`, `oauth_refresh_enc`), synchronisation state, signature
- `folders`: IMAP folder, role (inbox, sent, drafts, trash, junk, archive…), synchronisation cursor (`uidvalidity`, `uidnext`, `highest_modseq`, `min_uid`, `max_uid`, `backfill_done`)
- `messages`: metadata and flags, unique `(folder_id, uid)`, `thread_id`, snippet
- `message_bodies`: bodies downloaded on demand (purged after `CACHE_TTL`)
- `attachments`: metadata from BODYSTRUCTURE, `blob_sha256` once downloaded
- `messages_fts`: full-text index (subject, sender, recipients, body)
- `labels`, `contacts` (address book), `auto_replies`, `auto_reply_log`
- `drafts`, `uploads`, `outbox`, `notifications`, `sessions`, `settings`, `oauth_states`, `blobs`, `meta`

Migrations: `backend/migrations/NNNN_*.sql`, applied at startup, one transaction each, never changed once released.

## IMAP synchronisation

For each account, a **worker**:

1. lists the folders (roles through SPECIAL-USE, otherwise usual French/English names);
2. synchronises each active folder:
   - `SELECT` (with CONDSTORE when available). A UIDVALIDITY change empties the folder's cache.
   - **Fast path**: if UIDNEXT, EXISTS and HIGHESTMODSEQ have not moved, nothing to do.
   - New messages: `UID SEARCH UID n+1:*`, then batched FETCH (envelope, flags, BODYSTRUCTURE, a few headers) and snippets through partial FETCH (`BODY.PEEK[x]<0.1024>`).
   - Flags: `CHANGEDSINCE` (CONDSTORE), otherwise a periodic full refresh.
   - Deletions: if `EXISTS ≠ previous + new`, server and local UIDs are compared (no QRESYNC in go-imap v2).
3. **catches up on history** (backfill), newest to oldest, batch by batch, within a time budget per pass.

Every write is an *upsert* on `(folder_id, uid)`, and the `max_uid` cursor is saved after each batch: an interruption resumes without duplicates.

- **IDLE**: one dedicated connection per account waits on INBOX, restarted every 25 min. A notification synchronises the INBOX alone, after 1.5 s of grouping. Polling (`SYNC_INTERVAL`) stays on as a fallback.
- **Limits**: global number of simultaneous synchronisations, maximum IMAP connections (global and per account), idle connections closed after 90 s.
- **Errors**:
  - authentication refused → no more automatic attempts, notification;
  - network error → growing delay from 30 s to 15 min, with jitter;
  - rate limiting detected (`[LIMIT]`, "too many") → at least 10 min;
  - any network timeout (60 s by default) is **final** for that connection, which catches silent outages.

## Sending

1. The MIME message is built on the server: Bcc never written in the headers, Message-ID on the sender's domain, In-Reply-To/References for replies. It is stored in the blob store.
2. An `outbox` entry is created, due at "now + undo delay" (or at the scheduled time).
3. A bounded number of workers send it: connection, authentication, `MAIL` / `RCPT` / `DATA`.
4. The result is classified:
   - **5xx** → final failure, notification;
   - **4xx**, or network error **before the end of DATA** → retry (1 min, 5 min, 15 min, 1 h, 3 h), with no risk of a duplicate;
   - error **after the end of DATA**, or hard stop while sending → **ambiguous**, never sent again automatically. LightMail looks for the Message-ID in "Sent": found, the send is confirmed; otherwise the user decides.
5. After success: `\Answered` or `$Forwarded` flag on the original message, copy to "Sent" if the provider does not do it (checked by Message-ID), draft deleted.

## Interface

React application served by the backend, with fragment routing (`#/…`). It only talks to the API (`fetch` + CSRF token) and the SSE stream.

Email HTML is shown in a `<iframe sandbox>` loaded from `/body.html`, never injected into the page. Fragments quoted in replies are sanitised on the server (no `<style>`), then cleaned again in the browser.

The API is versioned and described in OpenAPI: a desktop client could reuse it, or embed the binary in a WebView.
