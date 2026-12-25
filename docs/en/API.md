# REST API

[Français](../API.md) · **English**

The LightMail interface runs entirely on this API: everything it does can be scripted. The full specification is in **OpenAPI 3.1** format:

- source file: [`backend/internal/api/openapi.yaml`](../../backend/internal/api/openapi.yaml)
- served by the application: `GET /api/v1/openapi.yaml`

## Conventions

- Versioned prefix: `/api/v1`.
- Authentication through the `lm_session` session cookie, obtained with `POST /api/v1/auth/login`.
- Every modifying request (`POST`, `PUT`, `PATCH`, `DELETE`) must send `X-CSRF-Token` (returned by `/auth/login` and `/auth/me`) and, for a JSON body, `Content-Type: application/json`. A request whose `Origin` header differs from `LIGHTMAIL_PUBLIC_URL` is refused.
- Errors: `{"error": {"code": "...", "message": "..."}}`, with the usual HTTP codes (400, 401, 403, 404, 409, 413, 415, 422, 429, 502, 504).
- Opaque cursor pagination: response `{"items": [...], "nextCursor": "..."}`, next request with `?cursor=...`.
- Real time: `GET /api/v1/events` (Server-Sent Events) with the `account`, `folders`, `messages`, `newmail`, `outbox` and `notification` events.

## Example (curl)

```bash
BASE=https://mail.example.com/api/v1
curl -s -c ck.txt -H 'Content-Type: application/json' -H "Origin: https://mail.example.com" \
  -d '{"username":"admin","password":"..."}' $BASE/auth/login        # → {"csrfToken":"..."}
TOKEN=...
curl -s -b ck.txt "$BASE/messages?view=unified&limit=20"
curl -s -b ck.txt "$BASE/search?q=from%3Aalice%20has%3Aattachment"
curl -s -b ck.txt -X POST -H 'Content-Type: application/json' -H "Origin: https://mail.example.com" \
  -H "X-CSRF-Token: $TOKEN" -d '{"ids":[42],"action":"archive"}' $BASE/messages/actions
```

## Main routes

| Area | Routes |
|---|---|
| Session | `POST /auth/login`, `GET /auth/me`, `POST /auth/logout`, `POST /auth/logout-all`, `POST /auth/password`, `GET /auth/sessions` (each session has an opaque `id`), `DELETE /auth/sessions/{id}` (signs out another session; `400 current_session` for the current one, `404` if unknown) |
| Two-factor authentication | `GET /auth/2fa`, `POST /auth/2fa/setup`, `POST /auth/2fa/enable`, `POST /auth/2fa/disable`, `POST /auth/2fa/recovery`; `/auth/login` accepts a `code` field and answers `401 totp_required` when it is missing |
| Providers | `GET /providers`, `GET /providers/detect?email=` |
| Accounts | `GET/POST /accounts` (the list includes `autoReply: {startAt, endAt}` when an automatic reply is on and not over), `POST /accounts/test`, `GET/PATCH/DELETE /accounts/{id}`, `POST /accounts/{id}/sync`, `/reconnect`, `/default`, `/revoke` |
| OAuth2 | `POST /oauth/{provider}/start`, `GET /oauth/{provider}/callback` |
| Folders | `GET/POST /folders`, `PATCH/DELETE /folders/{id}`, `GET /counters` |
| Messages | `GET /messages`, `GET /search`, `GET /messages/{id}`, `/body.html`, `/raw`, `/headers`, `/attachments/{att}`, `POST /messages/actions`, `POST /messages/{id}/edit-draft` |
| Writing | `POST /uploads`, `DELETE /uploads/{id}`, `GET/POST /drafts`, `GET/PUT/DELETE /drafts/{id}`, `POST /messages/send` (`sendAt`: scheduled send, `400 invalid_send_at`), `GET /contacts` (autocompletion: saved contacts first, marked `saved`) |
| Automatic reply (per account) | `GET/PUT /accounts/{id}/auto-reply` (`{"enabled", "startAt", "endAt", "subject", "bodyHtml", "contactsOnly", "allow", "deny"}`; `*`/`?` patterns, no `@` = domain; `400 invalid_period`, `empty_body`, `invalid_pattern`) |
| Address book (per user) | `GET/POST /address-book` (`{"name", "email", "notes"}`, `409 contact_exists`), `PUT/DELETE /address-book/{id}` (`404` for another user's contact) |
| Labels (per user) | `GET/POST /labels` (`{"name", "color", "protected"}`, colour `#rrggbb`; `409 label_exists`, `label_limit`), `PUT/DELETE /labels/{id}` (deleting removes the label from the messages and returns `{"failed"}`), view `GET /messages?view=label&labelId=` ([details](#labels)) |
| Send queue | `GET /outbox`, `POST /outbox/{id}/cancel`, `POST /outbox/{id}/retry`, `DELETE /outbox/{id}` |
| Other | `GET /notifications`, `POST /notifications/read`, `DELETE /notifications[/{id}]`, `GET /events`, `GET/PUT /settings`, `GET /branding/logo`, `GET /metrics` (token), `GET /health` |
| Administration (administrators, otherwise `403`) | `GET /status`, `GET /metrics` (session), `POST/DELETE /branding/logo`, `GET/POST /users` (creation: `{"username", "password", "isAdmin"}`, `409 username_taken`), `PATCH /users/{id}` `{"isAdmin": bool}`, `DELETE /users/{id}` (not oneself; deletes their mail accounts and local data); `409 last_admin` protects the last administrator |

## Good to know

- Every message action (read, archive, move, delete…) goes through `POST /messages/actions`, which accepts up to 1,000 ids and returns the result message by message.
- Sending is asynchronous: `202` with the queue entry, then the result arrives through SSE.
- `POST /users`, `PATCH` and `DELETE /users/{id}` require `confirmPassword`, the administrator's password.

### Labels

- Set or remove: `POST /messages/actions` with `"action": "label"` or `"unlabel"` and `labelId`.
- Each message exposes its `keywords`: the server's and, on a server that refuses IMAP keywords (Outlook), those stored in LightMail.
- A `protected` label keeps its messages out of bulk deletions: `trash` or `delete` on several ids returns them in `skipped`, and `POST /messages/delete-all` counts them in `skipped`. A single message can still be deleted.
