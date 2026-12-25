# Operations and troubleshooting

[Français](../OPERATIONS.md) · **English**

Monitor LightMail, read its logs and fix common problems.

## Useful commands

| Need | Command |
|---|---|
| Container status | `docker compose ps` |
| Logs (JSON) | `docker compose logs -f lightmail` |
| Readable logs | `LIGHTMAIL_LOG_FORMAT=text` in `.env`, then `docker compose up -d` |
| More detail | `LIGHTMAIL_LOG_LEVEL=debug` (no secret is logged, even in debug) |
| Version | `docker compose exec lightmail lightmail version` |
| HTTP health | `curl -s http://127.0.0.1:8080/api/v1/health` |
| Resource use | `docker stats lightmail` |
| Prometheus metrics | `curl -H "Authorization: Bearer $TOKEN" http://127.0.0.1:8080/api/v1/metrics` (token `LIGHTMAIL_METRICS_TOKEN`) |
| Detailed status (administrators) | *Settings › About*, or `GET /api/v1/status` |
| Backup | `docker compose exec lightmail lightmail backup` ([Backups](BACKUP.md)) |
| Forgotten admin password | `docker compose exec -T lightmail lightmail user set-password admin <<< 'new-password'` |
| Schema version | `docker compose exec lightmail lightmail migrate` |

The image has no shell (distroless), on purpose: `docker compose exec lightmail sh` does not work. To inspect the data, mount the volume in a throwaway container:

```bash
docker run --rm -it -v lightmail_lightmail-data:/data:ro alpine sh
```

## Health and restarts

- Docker `HEALTHCHECK` every 30 s: `lightmail healthcheck` calls `/api/v1/health`, which checks database access.
- `restart: unless-stopped`: automatic restart after a crash or a host reboot.
- Docker logs rotate: 3 files of 10 MB.

## Metrics

| Metric | Description |
|---|---|
| `lightmail_process_resident_bytes` | Resident memory (VmRSS) |
| `lightmail_go_heap_alloc_bytes`, `lightmail_go_sys_bytes` | Go heap, memory reserved by the runtime |
| `lightmail_cpu_seconds_total` | CPU time used |
| `lightmail_goroutines` | Goroutines |
| `lightmail_http_requests_total{class}`, `lightmail_http_request_duration_seconds` | API requests and latency |
| `lightmail_sync_runs_total{result}`, `lightmail_sync_duration_seconds` | Synchronisations and duration |
| `lightmail_messages_synced_total` | Headers stored |
| `lightmail_imap_errors_total`, `lightmail_smtp_errors_total`, `lightmail_smtp_sent_total` | Errors and sends |
| `lightmail_imap_connections`, `lightmail_imap_idle_connections` | Open IMAP connections, of which IDLE |
| `lightmail_messages_cached`, `lightmail_bodies_cached`, `lightmail_blob_bytes`, `lightmail_database_bytes` | Cache size |

## Common problems

| Symptom | Fix |
|---|---|
| Restart loop, `MASTER_KEY does not match this database` | Wrong key mounted: put the right `secrets/master_key` back, or add the old one in `LIGHTMAIL_MASTER_KEY_OLD` |
| `LIGHTMAIL_MASTER_KEY ... is required` | `secrets/master_key` missing: [generate the key](INSTALL.md#3-generate-the-encryption-key) |
| `LIGHTMAIL_MASTER_KEY_FILE: ... permission denied` | The container cannot read the key: `sudo chown 65532:65532 secrets/master_key && sudo chmod 600 secrets/master_key` |
| `open /data/.lock: permission denied` | The host data folder does not belong to `65532`: `sudo chown -R 65532:65532 <folder>` ([Installation](INSTALL.md#data-in-a-host-folder)) |
| Sign-in refused, 403 `bad_origin` | `LIGHTMAIL_PUBLIC_URL` does not match the browser's URL (scheme, domain, port) |
| Session lost over HTTP | Over HTTPS the cookie is `Secure`. For an HTTP test, `PUBLIC_URL` must start with `http://` (or set `LIGHTMAIL_COOKIE_SECURE=false`) |
| New mail shows up slowly | The reverse proxy must not buffer `/api/v1/events`. Also check `lightmail_imap_idle_connections` |
| Account in "Authentication required" | Password changed or OAuth2 token revoked: *Settings › Accounts › Reconnect* |
| `429 locked` at sign-in | Too many failures: wait (duration in `Retry-After`) |
| OAuth: `redirect_uri_mismatch` | The registered URI must be exactly `LIGHTMAIL_PUBLIC_URL` + `/api/v1/oauth/<provider>/callback` |
| Gmail asks to reconnect every week | OAuth application in *Testing* mode (7-day tokens), see [OAuth2](OAUTH.md) |
| Every connection shows the proxy's IP | The proxy is missing from `LIGHTMAIL_TRUSTED_PROXIES` ([Installation](INSTALL.md#option-c-your-own-reverse-proxy)) |

## Automatic maintenance

Every 10 minutes, LightMail:

- removes expired sessions and OAuth states, and notifications older than 90 days;
- deletes orphan uploads older than 7 days;
- purges message bodies older than `CACHE_TTL`;
- trims the attachment cache beyond `CACHE_MAX_MB` or `CACHE_TTL`;
- deletes orphan files and runs `PRAGMA optimize`.
