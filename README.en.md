# LightMail

[Français](README.md) · **English**

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/lightmail-dark.png">
  <img alt="LightMail interface: unified inbox, accounts grouped by category, colour labels and a message being read" src="docs/images/lightmail-light.png">
</picture>

A **lightweight, multi-account, self-hosted** webmail client: one Go binary with the React interface built in, an SQLite database, a ~34 MB Docker image and ~25 MB of memory at rest.

## Features

- **Accounts**: Gmail and Outlook / Microsoft 365 with OAuth2, and any IMAP/SMTP account (Yahoo, iCloud, Fastmail, Proton through Bridge, your own server…).
- **Reading**: unified inbox, folders, colour labels, search with operators (`from:`, `has:attachment`, `is:unread`…).
- **Safe email display**: sanitised, isolated HTML, remote images blocked by default.
- **Writing**: synced drafts, undo send, scheduled send, automatic replies.
- **Several users**, two-factor authentication (TOTP), secrets encrypted at rest.
- **Operations**: verifiable backup and restore, Prometheus metrics, amd64 and arm64.

## Quick start

You need Docker with Compose v2, a domain name and HTTPS (a Caddy service is included).

```bash
mkdir -p /opt/lightmail/deployments /opt/lightmail/secrets && cd /opt/lightmail
BASE=https://github.com/cyril59310/LightMail/releases/latest/download
curl -fsSLO $BASE/docker-compose.yml
curl -fsSL -o .env $BASE/default.env.example                 # then set LIGHTMAIL_PUBLIC_URL and LIGHTMAIL_ADMIN_PASSWORD
curl -fsSL -o deployments/Caddyfile $BASE/Caddyfile
docker run --rm ghcr.io/cyril59310/lightmail gen-key > secrets/master_key
sudo chown 65532:65532 secrets/master_key && sudo chmod 600 secrets/master_key
LIGHTMAIL_DOMAIN=mail.example.com docker compose --profile caddy up -d
```

Open `https://mail.example.com`, sign in as `admin`, then **Add account**.

Cloudflare Tunnel, your own reverse proxy or a data folder on the host: see [Installation](docs/en/INSTALL.md).

> ⚠️ **Keep a copy of `secrets/master_key` off the server.** Without it, the stored passwords and tokens are lost (your emails stay with your provider).

## Documentation

**Install and run**
[Installation](docs/en/INSTALL.md) · [Google and Microsoft OAuth2](docs/en/OAUTH.md) · [IMAP/SMTP accounts](docs/en/CUSTOM_IMAP.md) · [Upgrades](docs/en/UPGRADE.md) · [Backups](docs/en/BACKUP.md) · [Operations and troubleshooting](docs/en/OPERATIONS.md)

**Understand**
[Security](docs/en/SECURITY.md) · [Architecture](docs/en/ARCHITECTURE.md) · [Limitations](docs/en/LIMITATIONS.md)

**Contribute**
[Development](docs/en/DEVELOPMENT.md) · [Tests and measurements](docs/en/TESTING.md) · [REST API](docs/en/API.md)

## License

MIT, see [LICENSE](LICENSE).
