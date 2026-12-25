# Installation

[Français](../INSTALL.md) · **English**

Install LightMail on a Linux server with Docker, then serve it over HTTPS.

## Requirements

- A Linux server, amd64 or arm64 (Debian, Ubuntu, Rocky, Fedora…: only Docker matters).
- Docker Engine 24+ with the Compose v2 plugin.
- A domain name pointing to the server (needed for HTTPS and OAuth2).
- 1 vCPU and 256 MB free are enough for personal use. The container is limited to 512 MiB by default.

## 1. Get the files

The `ghcr.io/cyril59310/lightmail` image (amd64, arm64) is published with every [release](https://github.com/cyril59310/LightMail/releases). Three files are enough:

```bash
mkdir -p /opt/lightmail/deployments /opt/lightmail/secrets && cd /opt/lightmail
BASE=https://github.com/cyril59310/LightMail/releases/latest/download
curl -fsSLO $BASE/docker-compose.yml
curl -fsSL -o .env $BASE/default.env.example
curl -fsSL -o deployments/Caddyfile $BASE/Caddyfile     # only for the bundled Caddy (step 5)
docker compose pull
```

The compose file uses the `latest` tag. To pin a version, add `LIGHTMAIL_VERSION=1.0.0` to `.env`.

> **From the sources**: clone the repository, then `docker compose -f docker-compose.yml -f docker-compose.build.yml up -d --build`.

## 2. Configure

Set at least these variables in `.env`:

| Variable | Purpose |
|---|---|
| `LIGHTMAIL_PUBLIC_URL` | Exact public URL, without a path (`https://mail.example.com`). Used for OAuth2 redirects, the `Secure` cookie and the CSRF check. |
| `LIGHTMAIL_ADMIN_PASSWORD` | Password of the `admin` account, created on the **first** start only (10 characters minimum). You can remove it afterwards. |
| `LIGHTMAIL_GOOGLE_CLIENT_ID` / `_SECRET` | Optional: Gmail with OAuth2 ([OAUTH.md](OAUTH.md)) |
| `LIGHTMAIL_MICROSOFT_CLIENT_ID` / `_SECRET` / `_TENANT` | Optional: Microsoft with OAuth2 ([OAUTH.md](OAUTH.md)) |

Every variable is documented in [`.env.example`](../../.env.example). Each secret also accepts a `*_FILE` variant for Docker secrets, for example `LIGHTMAIL_GOOGLE_CLIENT_SECRET_FILE=/run/secrets/google_secret`.

## 3. Generate the encryption key

```bash
docker run --rm ghcr.io/cyril59310/lightmail gen-key > secrets/master_key
sudo chown 65532:65532 secrets/master_key && sudo chmod 600 secrets/master_key
```

This key encrypts the IMAP/SMTP passwords and the OAuth2 tokens.

- It is **never** included in backups: keep a copy off the server (password manager).
- It must belong to the container user (`65532`). Otherwise the start fails with `permission denied`.
- With rootless Docker or Podman, the UID is shifted: `podman unshare chown 65532:65532 secrets/master_key`.

LightMail refuses to start without a key, or with a key that does not match the database.

## 4. Start

```bash
docker compose up -d
docker compose ps                 # STATUS must become "healthy"
docker compose logs -f lightmail
```

Port 8080 is published on `127.0.0.1` only. Set `LIGHTMAIL_BIND_ADDRESS` to `0.0.0.0` only if the reverse proxy runs on another machine, and filter the port then: Docker publishes ports **past the host firewall** (ufw, firewalld).

### Data in a host folder

By default, data lives in the `lightmail-data` volume. To use a host folder instead, it must belong to `65532`:

```bash
sudo mkdir -p /home/docker/lightmail
sudo chown -R 65532:65532 /home/docker/lightmail && sudo chmod 700 /home/docker/lightmail
```

In `docker-compose.yml`, replace `lightmail-data:/data` with `/home/docker/lightmail:/data`.

To move the data from the volume: `docker compose down`, copy `/var/lib/docker/volumes/lightmail_lightmail-data/_data/` into the folder (`sudo cp -a`), run the `chown -R` again, then `docker compose up -d`.

## 5. HTTPS

### Option A: bundled Caddy (simplest)

```bash
LIGHTMAIL_DOMAIN=mail.example.com docker compose --profile caddy up -d
```

Caddy gets and renews the Let's Encrypt certificate. Ports 80 and 443 must be open.

### Option B: Cloudflare Tunnel

An outbound connection to Cloudflare: no port to open, and the server's IP stays hidden.

1. In Cloudflare: *Zero Trust › Networks › Tunnels › Create a tunnel* (type *Cloudflared*). Copy the token into `.env`: `LIGHTMAIL_TUNNEL_TOKEN=eyJh...`
2. *Public Hostname* tab: add `mail.example.com`, service **`HTTP`**, URL **`lightmail:8080`** (the Docker service name, not `localhost`).
3. Start:
   ```bash
   docker compose --profile cloudflared up -d
   docker compose logs cloudflared   # "Registered tunnel connection" ×4
   ```

If cloudflared is installed **on the host** rather than in a container, do not enable the profile, and use `http://localhost:8080` as the service.

The tunnel token gives control of the domain: never commit it, and regenerate it (*Refresh token*) if it leaks.

### Option C: your own reverse proxy

Examples: [nginx](../../deployments/nginx.conf), [Traefik](../../deployments/traefik-labels.yml), [Caddyfile](../../deployments/Caddyfile). The proxy must:

- pass `Host` and `X-Forwarded-For` (appended to the existing list, like nginx's `$proxy_add_x_forwarded_for`);
- **disable buffering** on `/api/v1/events` (real-time updates);
- accept request bodies of at least 40 MB (attachments);
- leave the `Content-Security-Policy` header untouched.

**Trusted proxies.** LightMail reads `X-Forwarded-For` only from the proxies in `LIGHTMAIL_TRUSTED_PROXIES`. The default, `auto`, covers the loopback and the Docker networks attached to the container: bundled Caddy, cloudflared, a proxy installed on the host.

- A proxy on **another machine** is added by its address: `LIGHTMAIL_TRUSTED_PROXIES=auto,192.168.1.10/32`.
- Do not declare a whole local network: any machine on it could then pick its own IP and bypass the brute-force protection.
- The resulting list is logged at startup (`trusted_proxies`). If every connection shows the proxy's IP, the proxy is missing from that list.

## 6. First sign-in

1. Open `https://mail.example.com` and sign in as `admin`.
2. **Add account**, then pick the provider.
3. Recent messages show up in under a second, the history follows in the background.

## Users

Administrators manage users in *Settings › Users*: create, change role, delete. Each action asks for their password again. Other users only manage their own mail accounts and settings. The first user is an administrator, and at least one always remains.

From the command line:

```bash
docker compose exec lightmail lightmail user list
docker compose exec lightmail lightmail user create alice             # password read from standard input
docker compose exec lightmail lightmail user create bob --admin
docker compose exec lightmail lightmail user set-admin alice on       # on / off
docker compose exec -T lightmail lightmail user set-password admin <<< 'new-password'
docker compose exec lightmail lightmail user reset-2fa alice          # turns two-factor authentication off
```

`set-password` and `reset-2fa` close all of the user's sessions.

## Renaming the application

- Displayed name: `LIGHTMAIL_APP_NAME=MyMail` in `.env`.
- Technical name (binary, image, `LIGHTMAIL_` prefix): `backend/internal/config/config.go` (`Prefix`), `Dockerfile`, `docker-compose.yml` and `frontend/index.html`.

## Resources

| Variable | Default | Effect |
|---|---|---|
| `LIGHTMAIL_MEM_LIMIT` / `LIGHTMAIL_CPUS` | `512m` / `1.0` | Docker limits |
| `LIGHTMAIL_GOMEMLIMIT` | `384MiB` | Soft limit of the Go garbage collector (keep it below `MEM_LIMIT`) |
| `LIGHTMAIL_SYNC_INTERVAL` | `5m` | Synchronisation interval, on top of IDLE |
| `LIGHTMAIL_SYNC_IDLE` | `true` | One IMAP IDLE connection per account, for instant new mail |
| `LIGHTMAIL_IMAP_MAX_CONNS_PER_ACCOUNT` | `2` | Working IMAP connections per account (+1 for IDLE) |
| `LIGHTMAIL_SYNC_MAX_MESSAGES_PER_FOLDER` | `0` (all) | Maximum headers kept per folder |
| `LIGHTMAIL_CACHE_MAX_MB` / `LIGHTMAIL_CACHE_TTL` | `1024` / `720h` | Cache of message bodies and attachments |
| `LIGHTMAIL_MAX_USER_UPLOADS_MB` | `500` | Quota of attachments being composed, per user (`0` = unlimited, at least `LIGHTMAIL_MAX_ATTACHMENT_MB`). Once reached, files older than an hour that no draft uses are freed; otherwise the upload is refused (`413 upload_quota`). |
