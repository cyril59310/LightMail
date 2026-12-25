# Security

[Français](../SECURITY.md) · **English**

How LightMail protects accounts, secrets and the interface, and what it does not protect.

## Threat model

| Threat | Measures |
|---|---|
| Malicious email (XSS, tracking, fake screen) | Sanitised HTML (bluemonday), dedicated `script-src 'none'` CSP, `sandbox` iframe without scripts, remote images blocked by default, attachments never rendered in the app's origin |
| Session theft, CSRF | `HttpOnly`, `SameSite=Lax` cookie, `Secure` over HTTPS; per-session CSRF token (`X-CSRF-Token`); `Origin` and `Sec-Fetch-Site` checks; JSON body required |
| Sign-in brute force | Argon2id, progressive lockout by IP and by username, same answer for an unknown user, trusted devices |
| Secret leaks (database, backup, logs) | Context-bound AES-256-GCM, key kept out of the database and backups, masking in logs |
| Interception towards mail servers | Mandatory TLS (≥ 1.2), certificate and host name checked, explicit extra CA instead of a bypass |
| Mail credentials hijacked through a stolen session | See [Mail accounts](#mail-accounts) |
| SSRF through account settings | See [Outbound connections](#outbound-connections) |
| Container compromise | Distroless image without a shell, user 65532, read-only file system, `cap_drop: ALL`, `no-new-privileges`, no Docker socket |
| Booby-trapped files, path traversal | Files stored under their SHA-256 (the given name never reaches the disk), sanitised names (separators, control characters, bidi overrides), restore archives checked entry by entry |

## Email content

Emails are treated as untrusted data, in five layers:

1. **Server-side sanitising** (`bluemonday`, UGC policy extended to presentation attributes).
   - Removed: scripts, event handlers, forms, `iframe`/`object`/`embed`, `svg`, `math`, `meta`, `base`, `link`, `javascript:`, `vbscript:` and `data:text/html` URLs.
   - Kept: raster `data:` images (png, jpeg, gif, webp, bmp).
   - A second pass rewrites `cid:` to the local endpoint, removes `http(s)` images that were not allowed, and counts the blocked remote content, CSS `url()` included.
2. **`/api/v1/messages/{id}/body.html` endpoint**: CSP `default-src 'none'; script-src 'none'; img-src 'self' data:` (plus `https:` only with `?remote=1`), `form-action 'none'`, `base-uri 'none'`, `frame-ancestors 'self'`, `sandbox` directive.
3. **Browser**: `<iframe sandbox="allow-same-origin allow-popups allow-popups-to-escape-sandbox">`. Without `allow-scripts`, no script runs, even if the sanitiser had a flaw. Links open with `target=_blank` and `rel="noreferrer"`, `Referrer-Policy: no-referrer`.
4. **Attachments**: served as `application/octet-stream` with `Content-Disposition: attachment`, `X-Content-Type-Options: nosniff` and a `sandbox` CSP. Only raster images display inline (`cid:` images).
5. **Compose editor**: it runs in the page, outside the iframe. Any fragment taken from an email (quote, reopened draft, signature) goes through a dedicated policy:
   - no `<style>` block;
   - `style` attributes limited to an allow-list (colours, fonts, margins, borders…): `position`, `z-index`, `transform`, `display` and other layout properties are removed;
   - the browser cleans the fragment again (`cleanFragment`), and the editing area (`contain: paint`) clips anything trying to get out.

   An email therefore cannot draw a fake screen over the interface.

Tests cover 22 known XSS vectors, the HTML endpoint end to end and a booby-trapped HTML attachment (`internal/mime/mime_test.go`, `internal/app/e2e_test.go`).

## Signing in

### Passwords and sessions

- **Passwords**: Argon2id (m = 19 MiB, t = 2, p = 1, OWASP parameters), 10 characters minimum. At most two hashes at once; memory goes back to the system 2 s after the last one.
- **Sessions**: random 256-bit token, only its SHA-256 is stored. Expiry after 7 days of inactivity, 30 days at most (configurable).
- Changing the password closes the other sessions. *Sign out all sessions* is available, and each active session can be closed on its own.
- **Real time**: the `/events` stream of a revoked session is closed at once. It also re-checks its session every 25 s (command-line revocation, expiry). At most 16 streams per user.

### Brute-force protection

- **By IP**: 10 failures, then a lockout doubling from 1 min to 1 h.
- **By username**: 5 failures, then 30 s to 15 min.
- **Trusted devices** (OWASP recommendation): a successful sign-in sets a signed `lm_device` cookie (HMAC-SHA256, key derived from the master key), bound to the user, valid for 180 days.
  - `HttpOnly`, `SameSite=Strict` cookie, sent to `/api/v1/auth/login` only.
  - With this cookie, only the device's own counter applies (same thresholds), not the IP and username locks: an attacker who locks an account blocks new browsers, not the owner's usual one.
  - It replaces neither the password nor two-factor authentication. Rotating the master key invalidates it.
- **Re-confirmations** by a signed-in user (password change, two-factor authentication, recovery codes, user administration): a counter of the user's own, same thresholds, separate from the sign-in locks.
  - A stolen session cannot be used to guess the password.
  - Sign-in failures caused by someone else do not stop the owner from managing the account.
  - A correct password does not reset this counter, so it cannot restart attempts at the code that follows.

### Client IP address

- `X-Forwarded-For` is read only when the proxy is listed in `TRUSTED_PROXIES`. The list is read right to left: the first address that is not a trusted proxy is kept, and what the client wrote itself is ignored.
- `X-Real-IP` is never read.
- Default (`auto`): the loopback and the private networks directly attached to the machine (the proxy's Docker network), not every private network. Another machine on the local network therefore cannot change its address at every attempt.

### Two-factor authentication

- TOTP (RFC 6238: HMAC-SHA1, 30 s step, 6 digits, ±1 step of tolerance), enabled by each user in *Settings › Security*.
- The code is asked only after a correct password. An accepted code cannot be replayed, and wrong codes count towards brute-force protection.
- 10 single-use recovery codes (~50 bits each), stored hashed (SHA-256).
- Enabling it closes the other sessions; disabling it requires the password and a code.
- If lost: `lightmail user reset-2fa <name>` (also closes every session).

### Roles

- Only administrators reach the system status (`/status`), session-based metrics (`/metrics`), the logo and user management (`/users`). A regular user gets `403`.
- The last administrator cannot lose the role.
- Creating, promoting, demoting or deleting a user asks for the administrator's password again (`confirmPassword`). A stolen administrator session therefore cannot install a second administrator that would survive a password change. Refusals are logged (`administration refused: wrong password`).
- No open sign-up: the first administrator comes from `LIGHTMAIL_ADMIN_PASSWORD` or the command line.
- Every `/api/v1` route requires a session, except `health`, `auth/login`, `auth/me`, `branding/logo` (read) and `openapi.yaml`. Every resource is filtered by user. Both points are covered by automated tests.

## Mail accounts

- Changing an account's host, port or CA certificate requires **entering its password again**, tested against the new server: the stored password is never sent to a new destination.
- The servers and certificate of an OAuth2 account cannot be changed (the tokens belong to the provider).
- Switching between TLS and STARTTLS on the same host and port stays allowed.
- Every change is logged with the IP (`account servers changed`).

## Outbound connections

- The real IP address is checked **when connecting**, which defeats DNS rebinding.
  - Link-local and cloud metadata: always refused.
  - Private networks and loopback: reserved to administrators' accounts by default (`BLOCK_PRIVATE_NETWORKS=admins`, or `true` / `false`). The status is read again at every connection.
- Failures before the mail server is identified (connection, TLS, greeting) are summarised to the user, without the received answer or the certificate names. The detail goes to the logs.
- Connection tests and automatic discovery: 10 in a row, then 1 every 30 s per user (`429 rate_limited`). No port scanning, no brute-force relay towards other servers.
- The server never downloads a URL found in an email.

## HTTP headers

Strict `Content-Security-Policy` (`script-src 'self'`, `frame-ancestors 'none'`, `object-src 'none'`…), `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, `Cross-Origin-Opener-Policy` and `Cross-Origin-Resource-Policy: same-origin`, restrictive `Permissions-Policy`, `Strict-Transport-Security` over HTTPS, `Cache-Control: no-store` on the API.

## Secrets

| Secret | Storage |
|---|---|
| Master key | Docker secret (`secrets/master_key`, read-only), never in the database or backups |
| IMAP/SMTP passwords | `accounts.password_enc`: AES-256-GCM, context `account:<id>:password` |
| OAuth2 tokens | `accounts.oauth_access_enc` / `oauth_refresh_enc`: AES-256-GCM, separate contexts |
| PKCE `code_verifier` | `oauth_states.verifier_enc`: encrypted, single use, 10 min |
| OAuth2 client secrets | Environment variables or `*_FILE` files |
| Interface password | Argon2id hash |
| TOTP secret | `users.totp_secret_enc`: AES-256-GCM, context `user:<id>:totp` |
| Recovery codes | SHA-256 hashes in `users.totp_recovery` |

- Encrypted format: `v1.<key id>.<base64url(nonce‖ciphertext)>`.
- The **context** (table, row, field) is authenticated: a value copied to another account or field does not decrypt.
- At startup, an encrypted marker checks that the key matches the database; otherwise the start is refused.

**Logs**: attributes with a sensitive name (`password`, `token`, `secret`, `code`, `cookie`…) are replaced with `[REDACTED]`. `Bearer …`, `access_token=…` and similar patterns are masked in errors. URLs are logged without their query string, hence without OAuth codes. A test checks, over a full run, that the IMAP password, the admin password, the CSRF token and the session cookie never reach the logs.

## Rotating the master key

```bash
NEW=$(docker run --rm ghcr.io/cyril59310/lightmail gen-key)
OLD=$(cat secrets/master_key)
docker compose stop lightmail
docker compose run --rm --no-deps -e LIGHTMAIL_MASTER_KEY_FILE= \
  -e LIGHTMAIL_MASTER_KEY="$NEW" -e LIGHTMAIL_MASTER_KEY_OLD="$OLD" lightmail rotate-key
echo "$NEW" | sudo tee secrets/master_key >/dev/null   # keeps owner 65532
docker compose up -d
```

- `rotate-key` re-encrypts every secret in a single transaction, and refuses to run while the server is up.
- Older backups stay bound to the **old** key: keep it as long as you keep those backups.

## Recommendations

- Serve LightMail over HTTPS only. Port 8080 is published on `127.0.0.1` only: `LIGHTMAIL_BIND_ADDRESS=0.0.0.0` bypasses the host firewall, keep it for a remote proxy with the port filtered.
- Keep `LIGHTMAIL_BLOCK_PRIVATE_NETWORKS=admins`. Switch to `true` if no local mail server is needed, and use `false` only if every user is trusted.
- Update the image regularly ([Upgrading](UPGRADE.md)).
- Never commit `.env` or `secrets/` (already in `.gitignore`).
- Encrypt off-site backups: they hold metadata and cached bodies.

## Known limits

- The cache (headers, downloaded bodies, attachments) is stored **in clear** in the volume, like a desktop client. Encrypt the disk or volume if needed.
- Email style sheets stay active inside the isolated iframe, with no effect outside it.
