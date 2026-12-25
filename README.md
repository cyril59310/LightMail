# LightMail

**Français** · [English](README.en.md)

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/lightmail-dark.png">
  <img alt="Interface de LightMail : boîte unifiée, comptes classés par catégorie, étiquettes de couleur et lecture d'un message" src="docs/images/lightmail-light.png">
</picture>

Client mail web **léger, multi-comptes et auto-hébergé** : un binaire Go avec l'interface React intégrée, une base SQLite, une image Docker de ~34 Mo et ~25 Mo de mémoire au repos.

## Fonctionnalités

- **Comptes** : Gmail et Outlook / Microsoft 365 en OAuth2, et tout compte IMAP/SMTP (Yahoo, iCloud, Fastmail, Proton via Bridge, serveur personnel…).
- **Lecture** : boîte unifiée, dossiers, étiquettes de couleur, recherche avec opérateurs (`from:`, `has:attachment`, `is:unread`…).
- **Sécurité des emails** : HTML assaini et isolé, images distantes bloquées par défaut.
- **Rédaction** : brouillons synchronisés, annulation d'envoi, envoi programmé, réponse automatique.
- **Plusieurs utilisateurs**, double authentification (TOTP), secrets chiffrés au repos.
- **Exploitation** : sauvegarde et restauration vérifiables, métriques Prometheus, amd64 et arm64.

## Installation rapide

Il faut Docker avec Compose v2, un nom de domaine et HTTPS (un Caddy est fourni).

```bash
mkdir -p /opt/lightmail/deployments /opt/lightmail/secrets && cd /opt/lightmail
BASE=https://github.com/cyril59310/LightMail/releases/latest/download
curl -fsSLO $BASE/docker-compose.yml
curl -fsSL -o .env $BASE/default.env.example                 # puis renseignez LIGHTMAIL_PUBLIC_URL et LIGHTMAIL_ADMIN_PASSWORD
curl -fsSL -o deployments/Caddyfile $BASE/Caddyfile
docker run --rm ghcr.io/cyril59310/lightmail gen-key > secrets/master_key
sudo chown 65532:65532 secrets/master_key && sudo chmod 600 secrets/master_key
LIGHTMAIL_DOMAIN=mail.example.com docker compose --profile caddy up -d
```

Ouvrez `https://mail.example.com`, connectez-vous avec `admin`, puis **Ajouter un compte**.

Cloudflare Tunnel, votre propre reverse proxy ou un dossier de données sur l'hôte : voir [Installation](docs/INSTALL.md).

> ⚠️ **Gardez une copie de `secrets/master_key` hors du serveur.** Sans elle, les mots de passe et jetons enregistrés sont perdus (vos emails, eux, restent chez votre fournisseur).

## Documentation

**Installer et exploiter**
[Installation](docs/INSTALL.md) · [OAuth2 Google et Microsoft](docs/OAUTH.md) · [Comptes IMAP/SMTP](docs/CUSTOM_IMAP.md) · [Mises à jour](docs/UPGRADE.md) · [Sauvegardes](docs/BACKUP.md) · [Exploitation et diagnostic](docs/OPERATIONS.md)

**Comprendre**
[Sécurité](docs/SECURITY.md) · [Architecture](docs/ARCHITECTURE.md) · [Limitations](docs/LIMITATIONS.md)

**Contribuer**
[Développement](docs/DEVELOPMENT.md) · [Tests et mesures](docs/TESTING.md) · [API REST](docs/API.md)

## Licence

MIT, voir [LICENSE](LICENSE).
