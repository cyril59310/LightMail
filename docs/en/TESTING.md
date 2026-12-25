# Tests and measurements

[Français](../TESTING.md) · **English**

Measured on **25 December 2026**, on LightMail **1.0.0**. Every value comes from commands that were actually run; nothing is extrapolated. What could not be tested is listed at the end.

## Environment

| Item | Value |
|---|---|
| Host | Windows 11 Pro, Docker Desktop 29.10.1 (Linux VM, 6 vCPU, 16 GB) |
| LightMail container | `1.0.0` image built from the repository (33.7 MB), limits **1 CPU / 512 MiB**, `GOMEMLIMIT=384MiB`, read-only file system |
| Test mail server | `cmd/devmail` (in-memory go-imap v2 + go-smtp, over TLS), in **another container** on the same Docker network |
| Tools | Go 1.27.5, Node 25.5, React 19.3, Vite 8.4, Vitest 5.1, TypeScript 7.1 |

The test server is local: durations include **neither Internet latency nor the providers' rate limits**. A real synchronisation will be slower and will mostly depend on the provider.

## Automated tests

| Suite | Result |
|---|---|
| `go vet ./...` | Nothing reported |
| `go test ./...` | **131 tests, all passing** |
| `go test -race ./...` (`golang:1.27` container) | All passing, **no race detected** |
| `tsc --noEmit` (strict TypeScript) | No error |
| `vitest` | **24 tests, all passing** |

### What the Go tests cover

| Package | Tests | Coverage |
|---|---|---|
| `app` (HTTP end to end) | 23 | Private routes without a session → 401; session and CSRF; brute-force protection; forged OAuth callback; full mail flow (sync, reading, booby-trapped HTML under CSP, HTML attachment served as `octet-stream`, search, sending, invisible Bcc); folders; logo; two-factor authentication; address book isolated per user; administrator-only features; user management and password confirmation; automatic reply; scheduled send; labels, including on a server without keywords; upload quota; real-time stream closed with the session; trusted devices; outbound connection policy; server change requiring the password |
| `store` | 13 | Idempotent migrations, default account, upsert without duplicates, threads, accent-insensitive FTS, sorting, single-use OAuth state, send queue, contacts, labels (including protected ones), quota, **key rotation** |
| `mime` | 12 | **22 XSS vectors**, remote images and CSS `url()` blocked, `cid:`, `noreferrer` links, booby-trapped file names, BODYSTRUCTURE, decoding, character sets, composition (no Bcc, header injection) |
| `auth` | 9 | Argon2id, sessions (expiry, sign-out), lockout, TOTP (RFC 6238) and two-factor sign-in, re-confirmation limits, trusted device escaping the lock |
| `autoconfig` | 8 | Configuration file parsing (plain text and invalid hosts refused), discovery, internationalised domain names, STARTTLS probe, blocked destination |
| `config` | 7 | Required key, `*_FILE` secrets, invalid values refused |
| `syncer` | 7 | Initial sync and backfill, changes made by another client, bodies on demand, **restart without duplicates**, **UIDVALIDITY change**, independent accounts, IDLE notification, **silent outage** |
| `crypto` | 6 | Encryption, unique nonce, context binding, tampering detected, multi-key rotation |
| `smtpx` | 6 | Sending, Bcc in the envelope, authentication refused, untrusted certificate, **temporary / permanent / ambiguous** classification, XOAUTH2 |
| `imapx` | 5 | Untrusted certificate and plain text refused, folder roles, FETCH, flags, MOVE, APPEND, XOAUTH2 and revoked token |
| `oauth` | 5 | Full flow against a fake OIDC provider (**PKCE** checked), `state` replay and CSRF refused, claim checks, **10 concurrent calls → 1 refresh**, `invalid_grant` |
| `outbox` | 5 | Single copy in Sent, undo, retry, permanent failure, **ambiguous send never resent automatically** |
| `api` | 4 | Client address behind a proxy, destination change, preview type, rate limiter |
| `autoreply` | 4 | Patterns, allow and deny lists, eligibility, system senders skipped |
| `netx` | 4 | Address filter (cloud metadata, link-local, private), self-signed certificate refused then accepted with its CA, final timeout |
| `search` | 3 | Operators, dates and time zone, **inert FTS5 injection**, translation to IMAP SEARCH |
| `backup`, `events`, `legal`, `logging` | 2 each | Backup → loss → restore, booby-trapped archive (`../`) refused; real-time stream limit; legal pages; **secret masking** |
| `accounts`, `blobs` | 1 each | Error messages that leak nothing; deduplication and malicious ids |

The frontend tests cover address parsing, forgotten-attachment detection, HTML escaping and labels.

## Performance

Method (`scripts/bench.sh`): `devmail` generates N messages per account (text, HTML with a tracking image, one attachment in 17, accents). `cmd/bench` adds the accounts through the real API, times the synchronisation, then measures each request 30 times (p50 / p95), from a container on the same network. `docker stats` is sampled throughout.

"Memory" is the `docker stats` value: it includes the page cache of the SQLite files. "RSS" is the process's resident memory.

### Memory and CPU

| Situation | Memory | RSS | CPU |
|---|---|---|---|
| Idle, no account | **10.6 MiB** | 23.4 MB | 0.07 % |
| 10,000 messages, idle after sync | 29.9 MiB | 36.9 MB | 0.04 % |
| 3 × 10,000 messages, idle | 51.0 MiB | 48.6 MB | 0.04 % |
| 100,000 messages, idle (85 MB database) | 82.0 MiB | 45.0 MB | 0.04 % |
| Peak during a sync | 30 to 82 MiB depending on volume | — | 100 % of a core (limit: 1 CPU) |

Database size: 8.6 MB for 10,000 messages, 84.9 MB for 100,000 (headers, snippets, full-text index).

### Initial synchronisation

| Volume | First messages visible | Full sync | Throughput | CPU used |
|---|---|---|---|---|
| 1 account × 10,000 | 0.07 s | **1.5 s** | 6,556 msg/s | 2.4 s |
| 3 accounts × 10,000 (in parallel) | 0.05 s | **3.3 s** | 9,217 msg/s | 5.9 s |
| 1 account × 100,000 | 0.12 s | **16.3 s** | 6,140 msg/s | 23.9 s |

### API latency (ms, p50 / p95)

| Request | 10,000 | 100,000 | 3 × 10,000 |
|---|---|---|---|
| Unified inbox, first page (50) | 0.8 / 1.0 | 1.0 / 1.3 | 1.0 / 2.0 |
| Next pages (scrolling) | 1.0 / 1.4 | 1.2 / 1.4 | 1.1 / 1.2 |
| Starred | 0.9 / 1.1 | 1.0 / 1.3 | 0.9 / 1.2 |
| Unread filter | 0.8 / 1.1 | 1.1 / 1.6 | 0.9 / 1.1 |
| Full text "facture" | 1.5 / 2.0 | 21.1 / 22.5 | 6.8 / 7.3 |
| `from:alice` | 1.3 / 1.4 | 2.9 / 3.5 | 2.7 / 3.2 |
| `has:attachment is:unread` | 2.4 / 3.3 | 7.8 / 8.2 | 8.2 / 8.9 |
| `subject:contrat after:2025-01-01` | 1.2 / 1.8 | 2.1 / 2.7 | 2.1 / 2.6 |
| Folders + counters | 2.1 / 2.4 | 17.1 / 19.3 | 6.0 / 6.7 |
| Opening a message (body fetched over IMAP) | 1.2 / 4.4 | 1.7 / 72.6 | 1.2 / 19.6 |
| Opening a message (body cached) | 0.7 / 0.9 | 0.7 / 0.8 | 0.7 / 0.8 |
| Sanitised HTML document | 0.5 / 0.7 | 0.5 / 0.6 | 0.4 / 0.6 |

## Resilience

Measured with 3 accounts of 2,000 messages.

| Scenario | Result |
|---|---|
| Silent network outage (IMAP container removed from the Docker network) | IDLE connections closed after **~3 min**. The 3 accounts switch to error at the next synchronisation (`SYNC_INTERVAL`, 5 min), with the cause shown. An IMAP operation in progress fails after `NET_TIMEOUT` (60 s), as the `TestSilentNetworkOutage` test checks. |
| Network back | **Automatic recovery in 31 s**, with no action. No message lost or duplicated (6,000 / 6,000). |
| Container restart | Clean stop in 0.6 s (`stopped` logged), healthy 5 s after restarting, data kept, no duplicates |
| Hard stop while sending | Covered by a test: the send is marked "uncertain" on restart, never resent automatically |

## Deployment

Run with the image built from the repository and the same settings as the reference `docker-compose.yml`:

- container **healthy** in 5 s, user `65532:65532`, read-only file system, `CapDrop=[ALL]`, 512 MiB limit;
- **no shell** in the image (`sh` and `/bin/sh` not found); `GET /` returns the interface with the full CSP and `X-Frame-Options: DENY`;
- **hot backup**, then **check**: `checksumsOk`, `integrityOk` and `keyMatches` all `true`;
- check with a **wrong key**: `keyMatches: false`, exit code 1;
- **restore** refused while the server runs (lock), then successful once stopped: a user created after the backup is gone as expected;
- **start with a wrong key** refused with an explicit message;
- **key rotation** (`rotate-key`, 3 secrets re-encrypted), then start with the new key only: healthy;
- **ARM64 image** built (`docker buildx --platform linux/arm64`) and run (`lightmail version`).

## Not tested

| Item | Reason | Still to do |
|---|---|---|
| Real Google and Microsoft OAuth2 | No OAuth application or test account. The flow is tested against a compliant fake OIDC provider (PKCE checked). | Create the applications ([OAuth2](OAUTH.md)), connect a Gmail account and a Microsoft account |
| Real providers (Gmail, Outlook, Yahoo, iCloud, Fastmail…) | No test credentials | Add one account of each, check special folders, sending and the copy in Sent |
| CONDSTORE path (`CHANGEDSINCE`) | The test server does not support it; only the fallback (full flag refresh) is tested | Test against Dovecot or Gmail |
| End-to-end interface test in a browser | The Playwright script from 0.1.0 was not kept in the repository, so it was not run again | Add it to the repository and run it |
| Firefox and Safari | — | Manual check |
| Tooled accessibility audit | Not done (ARIA roles, labels and keyboard navigation are present) | axe or Lighthouse audit |
| Load with many simultaneous users | Not measured: isolation between users is tested, not scaling | Benchmark with several simultaneous sessions |
| PostgreSQL | Not supported ([Limitations](LIMITATIONS.md)) | — |

## Reproducing

```bash
cd backend && go vet ./... && go test ./...                  # Go tests
cd frontend && npm run typecheck && npm test                 # frontend tests
make test-race                                               # race detector (Docker)
bash scripts/bench.sh                                        # 1 account × 10,000 messages
bash scripts/bench.sh 100000                                 # 1 account × 100,000
bash scripts/bench.sh 10000 3                                # 3 accounts × 10,000
```

Without Make, run the race detector like this from the repository root (in Git Bash, prefix the command with `MSYS_NO_PATHCONV=1`):

```bash
docker run --rm -v "$PWD/backend:/src" -w /src -e CGO_ENABLED=1 golang:1.27 go test -race ./...
```
