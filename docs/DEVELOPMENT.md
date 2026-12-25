# Développement

**Français** · [English](en/DEVELOPMENT.md)

Travailler sur LightMail sous Windows, sans Docker, puis publier une version.

Tout passe par une commande à la racine du dépôt : **`.\dev <commande>`** ([dev.cmd](../dev.cmd), qui lance [scripts/dev.ps1](../scripts/dev.ps1)). Elle fonctionne dans PowerShell, l'invite de commandes et le terminal de VS Code, sans toucher à la stratégie d'exécution.

## Prérequis

| Outil | Installation |
|---|---|
| Go (version de `backend/go.mod`) | `winget install GoLang.Go` |
| Node.js 22 ou plus récent | `winget install OpenJS.NodeJS` |
| Git | `winget install Git.Git` |

Docker, Make et Git Bash ne sont **pas** nécessaires pour développer.

## Première installation

```powershell
.\dev setup
```

Cette commande vérifie Go et Node, crée `.env` (réglé pour le local), le dossier `data\` et la clé `secrets\master_key`, puis installe les dépendances. Rien de ce qui existe déjà n'est écrasé.

Renseignez ensuite `LIGHTMAIL_ADMIN_PASSWORD` dans `.env` (10 caractères minimum) : le compte `admin` est créé au premier démarrage.

## Lancer l'application

```powershell
.\dev start
```

Lance le backend (`127.0.0.1:8080`) **et** Vite avec rechargement à chaud. Ouvrez **http://localhost:5173**. `Ctrl+C` arrête les deux.

Le code React est rechargé aussitôt. Après une modification du Go, relancez `.\dev start` (quelques secondes).

| Commande | Effet |
|---|---|
| `.\dev backend` | Backend seul, pour garder Vite ouvert dans un autre terminal |
| `.\dev frontend` | Vite seul (http://localhost:5173), avec un backend lancé ailleurs |
| `.\dev serve` | Application complète comme en production, à l'URL de `.env` (http://localhost:8080) |

## Configuration locale

Chaque commande lit **`.env`**. Par défaut :

| Élément | Valeur |
|---|---|
| Base, cache, sauvegardes | `data\` (`LIGHTMAIL_DATA_DIR`) |
| Clé de chiffrement | `secrets\master_key` (`LIGHTMAIL_MASTER_KEY_FILE`) |
| Adresse d'écoute | `127.0.0.1:8080` (`LIGHTMAIL_LISTEN`) |

Les mêmes `.env`, `data\` et `secrets\` servent à Docker Compose : une base créée d'un côté s'ouvre de l'autre.

Une variable définie dans le terminal l'emporte sur `.env`, le temps d'un lancement :

```powershell
$env:LIGHTMAIL_LOG_LEVEL = 'debug'; .\dev start
```

**URL publique avec Vite.** Le serveur refuse les requêtes dont l'`Origin` diffère de l'URL publique (protection CSRF). Avec `.\dev start` et `.\dev backend`, elle est donc forcée à `http://localhost:5173`, ou à `LIGHTMAIL_DEV_PUBLIC_URL` si défini. `.\dev serve` utilise `LIGHTMAIL_PUBLIC_URL` tel quel.

**OAuth en local.** Déclarez chez Google et Microsoft ([OAuth2](OAUTH.md)) les URI des modes utilisés :

- `.\dev start` : `http://localhost:5173/api/v1/oauth/google/callback` et `.../microsoft/callback`
- `.\dev serve` : `http://localhost:8080/api/v1/oauth/google/callback` et `.../microsoft/callback`

## Serveur mail de test

```powershell
.\dev mail          # 2 comptes de 2000 messages
.\dev mail 10000    # 10 000 messages par compte
```

Des serveurs IMAPS et SMTPS en mémoire, remplis de messages générés (pièces jointes, images de pistage, accents). Un nouveau message arrive pour `dev1` toutes les 60 s. Dans un second terminal, puis **Ajouter un compte** › serveur personnalisé :

| Champ | Valeur |
|---|---|
| Adresse | `dev1@devmail.test` (ou `dev2@…`) |
| Mot de passe | `devmail-pass-1` |
| IMAP | `127.0.0.1`, port `1993`, TLS |
| SMTP | `127.0.0.1`, port `1465`, TLS |
| Certificat CA | contenu de `data\devmail-ca.pem` |

- Le certificat change à chaque lancement : mettez à jour le CA du compte après un redémarrage.
- Les messages sont en mémoire et repartent de zéro.
- Pour joindre `127.0.0.1`, ajoutez le compte avec un administrateur (réglage par défaut `LIGHTMAIL_BLOCK_PRIVATE_NETWORKS=admins`).

## Commandes de maintenance

`.\dev cli` lance `lightmail` avec la configuration du projet :

```powershell
.\dev cli user list
.\dev cli user create alice          # mot de passe demandé
.\dev cli user set-password admin
.\dev cli backup                     # archive dans data\backups\
.\dev cli verify-backup data\backups\<fichier>.tar.gz
.\dev cli migrate
.\dev cli help
```

`restore` et `rotate-key` exigent que le serveur soit arrêté.

## Tests et construction

| Commande | Effet |
|---|---|
| `.\dev test` | `go vet`, tests Go, vérification TypeScript, tests Vitest |
| `.\dev build` | Construit `bin\lightmail.exe` avec l'interface intégrée |
| `.\dev clean` | Supprime `bin\`, `frontend\dist` et l'interface intégrée (`data\` est gardé) |

Avec Docker :

- **Détecteur de concurrence** (`go test -race`, qui demande CGO) : `make test-race`, ou la commande Docker de [Tests et mesures](TESTING.md#reproduire).
- **Mesures de performance** : `bash scripts/bench.sh` ([Tests et mesures](TESTING.md#performances)).

## Réinitialiser l'environnement

Arrêtez le serveur, puis supprimez `data\` pour repartir d'une base vide. Ne supprimez `secrets\master_key` qu'avec `data\` : sans la clé, les identifiants de la base sont illisibles.

## Dépannage

| Symptôme | Solution |
|---|---|
| `secrets\master_key introuvable` | `.\dev setup` |
| `Only one usage of each socket address` | Le port 8080 est pris (autre LightMail, conteneur Docker) : arrêtez-le (`docker compose down`) |
| Requêtes refusées (403) | Mauvaise URL : http://localhost:5173 avec `.\dev start`, l'URL de `.env` avec `.\dev serve` |
| Impossible de se connecter au premier démarrage | `LIGHTMAIL_ADMIN_PASSWORD` était vide : `.\dev cli user create admin --admin` |
| Accents illisibles dans la console | `chcp 65001` avant la commande |

## Publier une version

```bash
bash scripts/release.sh patch    # 1.0.0 → 1.0.1 (ou minor, major, 1.4.0, 1.4.0-rc.1)
bash scripts/release.sh          # publie la version actuelle de frontend/package.json
```

Le script vérifie que l'arbre est propre et à jour, commite le changement de version, crée le tag `vX.Y.Z` et le pousse.

Le workflow [release.yml](../.github/workflows/release.yml) prend le relais : tests, binaires Linux (amd64, arm64), image Docker `ghcr.io/cyril59310/lightmail`, puis release GitHub avec les notes tirées des commits. Une version à suffixe (`-rc.1`) est publiée en pré-release, sans le tag `latest`.

## Organisation du dépôt

| Dossier | Contenu |
|---|---|
| `backend/` | Go : `cmd/lightmail` (binaire), `cmd/devmail` (serveur de test), `cmd/bench` (mesures), `internal/*`, `migrations/` |
| `frontend/` | React + Vite + TypeScript |
| `deployments/` | Caddy, nginx, Traefik |
| `scripts/` | `dev.ps1`, `release.sh`, `bench.sh` |
| `docs/` | Documentation française, `docs/en/` pour l'anglais |
