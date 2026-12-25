# Upgrading

[Français](../UPGRADE.md) · **English**

Move to a new LightMail version, and go back if needed.

## Procedure

```bash
cd /opt/lightmail
docker compose exec lightmail lightmail backup                    # 1. backup first
docker compose cp lightmail:/data/backups ./backups-before-upgrade #    copy out of the container
docker compose pull lightmail                                     # 2. new image
docker compose up -d                                              # 3. restart (automatic migrations)
docker compose ps                                                 # 4. STATUS: healthy
```

- If you pinned the version (`LIGHTMAIL_VERSION=…` in `.env`), change it before step 2.
- Read the [release](https://github.com/cyril59310/LightMail/releases) notes and, below, the [changes to check](#changes-to-check).
- `docker-compose.yml` rarely changes: compare it with the one attached to the release.

**From the sources**: replace step 2 with `git pull && docker compose -f docker-compose.yml -f docker-compose.build.yml build`.

### What happens on restart

- Migrations (`backend/migrations/NNNN_*.sql`) run in order, each in its own transaction. A failed migration is rolled back and stops the start: the database stays intact.
- Shutdown is graceful: running requests finish (15 s at most) and SMTP sends already started complete. `stop_grace_period` is 30 s.
- A send cut off by a hard stop is marked "uncertain", never sent again automatically.

## Rolling back

Migrations cannot be undone. Restore the backup taken before the upgrade:

```bash
docker compose stop lightmail
# in .env: LIGHTMAIL_VERSION=<previous version>
docker compose pull lightmail
docker compose run --rm --no-deps lightmail restore /data/backups/<backup>.tar.gz
docker compose start lightmail
```

`restore` refuses a backup whose schema is newer than the installed version.

## Checking the version

```bash
docker compose exec lightmail lightmail version
docker compose exec lightmail lightmail migrate     # schema version
```

It is also shown in *Settings › About*.

## Changes to check

Check these if your `.env` or `docker-compose.yml` comes from an older version (0.x and 1.0.0-rc pre-releases).

| Setting | Before | Now | What to do |
|---|---|---|---|
| `LIGHTMAIL_BLOCK_PRIVATE_NETWORKS` | `false` in the old `.env.example`: every user reaches the local network | `admins`: only administrators' accounts reach it (Proton Bridge, `127.0.0.1`…) | Switch to `admins` if the instance has several users |
| Published port (`LIGHTMAIL_BIND_ADDRESS`) | 8080 on every interface, in plain HTTP, past the firewall | `127.0.0.1` only | Take the release's `docker-compose.yml`. Proxy on another machine: `LIGHTMAIL_BIND_ADDRESS=0.0.0.0` and filter the port |
| `LIGHTMAIL_TRUSTED_PROXIES` | Every private network: any LAN machine could fake its IP | `auto` (loopback and networks attached to the container) | Switch to `auto`, and add your remote proxy (`auto,192.168.1.10/32`) |
| `X-Real-IP` | Read | Ignored | The proxy must send `X-Forwarded-For` |
| User administration API | — | `POST /users`, `PATCH` and `DELETE /users/{id}` require `confirmPassword` | Update your scripts. The `lightmail user …` command line is not affected |

## Multi-architecture image

The published image covers amd64 and arm64. For your own registry:

```bash
docker buildx build --platform linux/amd64,linux/arm64 -t registry/lightmail:1.0.0 --push .
```

The binary is compiled in pure Go, without emulation: only the final image depends on the architecture.
