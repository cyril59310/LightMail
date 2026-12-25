# Development

[Français](../DEVELOPMENT.md) · **English**

Work on LightMail on Windows, without Docker, then release a version.

Everything goes through one command at the root of the repository: **`.\dev <command>`** ([dev.cmd](../../dev.cmd), which runs [scripts/dev.ps1](../../scripts/dev.ps1)). It works in PowerShell, the command prompt and the VS Code terminal, without touching the execution policy.

## Requirements

| Tool | Install |
|---|---|
| Go (version in `backend/go.mod`) | `winget install GoLang.Go` |
| Node.js 22 or newer | `winget install OpenJS.NodeJS` |
| Git | `winget install Git.Git` |

Docker, Make and Git Bash are **not** needed for development.

## First setup

```powershell
.\dev setup
```

This command checks Go and Node, creates `.env` (set up for local use), the `data\` folder and the `secrets\master_key` key, then installs the dependencies. Nothing that already exists is overwritten.

Then set `LIGHTMAIL_ADMIN_PASSWORD` in `.env` (10 characters minimum): the `admin` account is created on the first start.

## Running the application

```powershell
.\dev start
```

Starts the backend (`127.0.0.1:8080`) **and** Vite with hot reload. Open **http://localhost:5173**. `Ctrl+C` stops both.

React code reloads at once. After a Go change, run `.\dev start` again (a few seconds).

| Command | Effect |
|---|---|
| `.\dev backend` | Backend only, to keep Vite open in another terminal |
| `.\dev frontend` | Vite only (http://localhost:5173), with a backend started elsewhere |
| `.\dev serve` | Full application as in production, at the `.env` URL (http://localhost:8080) |

## Local configuration

Every command reads **`.env`**. Defaults:

| Item | Value |
|---|---|
| Database, cache, backups | `data\` (`LIGHTMAIL_DATA_DIR`) |
| Encryption key | `secrets\master_key` (`LIGHTMAIL_MASTER_KEY_FILE`) |
| Listen address | `127.0.0.1:8080` (`LIGHTMAIL_LISTEN`) |

The same `.env`, `data\` and `secrets\` are used by Docker Compose: a database created on one side opens on the other.

A variable set in the terminal overrides `.env` for one run:

```powershell
$env:LIGHTMAIL_LOG_LEVEL = 'debug'; .\dev start
```

**Public URL with Vite.** The server refuses requests whose `Origin` differs from the public URL (CSRF protection). With `.\dev start` and `.\dev backend`, it is therefore forced to `http://localhost:5173`, or to `LIGHTMAIL_DEV_PUBLIC_URL` when set. `.\dev serve` uses `LIGHTMAIL_PUBLIC_URL` as is.

**OAuth locally.** Register at Google and Microsoft ([OAuth2](OAUTH.md)) the URIs of the modes you use:

- `.\dev start`: `http://localhost:5173/api/v1/oauth/google/callback` and `.../microsoft/callback`
- `.\dev serve`: `http://localhost:8080/api/v1/oauth/google/callback` and `.../microsoft/callback`

## Test mail server

```powershell
.\dev mail          # 2 accounts of 2000 messages
.\dev mail 10000    # 10,000 messages per account
```

In-memory IMAPS and SMTPS servers, filled with generated messages (attachments, tracking images, accents). A new message arrives for `dev1` every 60 s. Run it in a second terminal, then **Add account** › custom server:

| Field | Value |
|---|---|
| Address | `dev1@devmail.test` (or `dev2@…`) |
| Password | `devmail-pass-1` |
| IMAP | `127.0.0.1`, port `1993`, TLS |
| SMTP | `127.0.0.1`, port `1465`, TLS |
| CA certificate | content of `data\devmail-ca.pem` |

- The certificate changes at every start: update the account's CA after a restart.
- Messages live in memory and start from scratch.
- To reach `127.0.0.1`, add the account as an administrator (default setting `LIGHTMAIL_BLOCK_PRIVATE_NETWORKS=admins`).

## Maintenance commands

`.\dev cli` runs `lightmail` with the project's configuration:

```powershell
.\dev cli user list
.\dev cli user create alice          # password prompted
.\dev cli user set-password admin
.\dev cli backup                     # archive in data\backups\
.\dev cli verify-backup data\backups\<file>.tar.gz
.\dev cli migrate
.\dev cli help
```

`restore` and `rotate-key` require the server to be stopped.

## Tests and builds

| Command | Effect |
|---|---|
| `.\dev test` | `go vet`, Go tests, TypeScript check, Vitest tests |
| `.\dev build` | Builds `bin\lightmail.exe` with the interface built in |
| `.\dev clean` | Removes `bin\`, `frontend\dist` and the embedded interface (`data\` is kept) |

With Docker:

- **Race detector** (`go test -race`, which needs CGO): `make test-race`, or the Docker command in [Tests and measurements](TESTING.md#reproducing).
- **Performance measurements**: `bash scripts/bench.sh` ([Tests and measurements](TESTING.md#performance)).

## Resetting the environment

Stop the server, then delete `data\` to start from an empty database. Only delete `secrets\master_key` together with `data\`: without the key, the credentials in the database cannot be read.

## Troubleshooting

| Symptom | Fix |
|---|---|
| `secrets\master_key introuvable` | `.\dev setup` |
| `Only one usage of each socket address` | Port 8080 is taken (another LightMail, a Docker container): stop it (`docker compose down`) |
| Requests refused (403) | Wrong URL: http://localhost:5173 with `.\dev start`, the `.env` URL with `.\dev serve` |
| Cannot sign in after the first start | `LIGHTMAIL_ADMIN_PASSWORD` was empty: `.\dev cli user create admin --admin` |
| Garbled accents in the console | `chcp 65001` before the command |

## Releasing a version

```bash
bash scripts/release.sh patch    # 1.0.0 → 1.0.1 (or minor, major, 1.4.0, 1.4.0-rc.1)
bash scripts/release.sh          # releases the current version of frontend/package.json
```

The script checks that the tree is clean and up to date, commits the version change, creates the `vX.Y.Z` tag and pushes it.

The [release.yml](../../.github/workflows/release.yml) workflow takes over: tests, Linux binaries (amd64, arm64), the `ghcr.io/cyril59310/lightmail` Docker image, then the GitHub release with notes generated from the commits. A version with a suffix (`-rc.1`) is published as a pre-release, without the `latest` tag.

## Repository layout

| Folder | Content |
|---|---|
| `backend/` | Go: `cmd/lightmail` (binary), `cmd/devmail` (test server), `cmd/bench` (measurements), `internal/*`, `migrations/` |
| `frontend/` | React + Vite + TypeScript |
| `deployments/` | Caddy, nginx, Traefik |
| `scripts/` | `dev.ps1`, `release.sh`, `bench.sh` |
| `docs/` | French documentation, `docs/en/` for English |
