# Backup and restore

[Français](../BACKUP.md) · **English**

Back up LightMail, check an archive, restore it, and move to another server.

## What is backed up

| Item | Included | Note |
|---|---|---|
| SQLite database: users, accounts, settings, folders, headers, cached bodies, drafts, outbox | Yes | Consistent snapshot (`VACUUM INTO`), taken while running |
| Attachments of drafts and pending sends | Yes | Needed to resume |
| Cache of received attachments | With `-with-cache` | Can be downloaded again from the servers |
| **Master key** | **No, on purpose** | Without it, the passwords and tokens in the archive are useless |

Your emails stay with your providers. A backup saves you from setting up the accounts again and downloading everything again.

The archive is a `tar.gz` holding `manifest.json` (version, schema, key id, SHA-256 of every file), `lightmail.db` and `blobs/…`.

## Creating a backup

```bash
docker compose exec lightmail lightmail backup                  # → /data/backups/lightmail-YYYYMMDD-HHMMSS.tar.gz
docker compose exec lightmail lightmail backup -out /data/backups/manual.tar.gz -with-cache
docker compose cp lightmail:/data/backups/manual.tar.gz ./      # copy out of the container
```

The archive holds personal data: **encrypt it** before sending it off the server (restic, borg, rclone with encryption…).

### Daily backup (cron on the host)

```cron
0 3 * * *  cd /opt/lightmail && docker compose exec -T lightmail lightmail backup >/dev/null
30 3 * * * find /var/lib/docker/volumes/lightmail_lightmail-data/_data/backups -name '*.tar.gz' -mtime +14 -delete
```

The image has no shell: old archives are removed from the host, on the volume. Check its path with `docker volume inspect lightmail_lightmail-data`. With a host folder mounted on `/data`, use `<folder>/backups`.

## Checking a backup

```bash
docker compose exec lightmail lightmail verify-backup /data/backups/manual.tar.gz
```

The check covers:

- the SHA-256 of every file, and that no unexpected file is present;
- entry names (`../`, absolute paths and special files are refused);
- database integrity (`PRAGMA integrity_check`);
- that the configured key decrypts the secrets (`keyMatches`).

The exit code is non-zero on any problem, so the command can feed monitoring.

## Restoring

```bash
docker compose stop lightmail
docker compose run --rm --no-deps lightmail restore /data/backups/manual.tar.gz
docker compose start lightmail
```

`restore`:

1. refuses to run while the server is up (data directory lock);
2. checks the whole archive before changing anything;
3. refuses an archive whose schema is newer than the installed version;
4. moves the current database aside to `/data/pre-restore-<date>/`;
5. installs the database and the files.

On restart, LightMail synchronises what changed since.

## Moving to another server

1. **Old server**: create a backup, then copy the archive, `.env` and `secrets/master_key` (over a secure channel).
2. **New server**: install Docker, get `docker-compose.yml` ([Installation](INSTALL.md#1-get-the-files)), put back `.env` and `secrets/master_key` with the same `LIGHTMAIL_VERSION`, then `docker compose pull`.
3. Copy the archive into the volume: `docker compose up -d && docker compose cp manual.tar.gz lightmail:/data/backups/`.
4. Restore it (see above).
5. Update DNS. If the domain changes, update `LIGHTMAIL_PUBLIC_URL` **and** the redirect URIs of the OAuth2 applications.

## Tested procedure

The full cycle was run on the reference deployment: hot backup, change, restore, original value back. A wrong key is detected (`keyMatches: false`) and refused at startup. Details in [Tests and measurements](TESTING.md#deployment).
