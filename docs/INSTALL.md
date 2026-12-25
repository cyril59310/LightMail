# Installation

**Français** · [English](en/INSTALL.md)

Installer LightMail sur un serveur Linux avec Docker, puis le servir en HTTPS.

## Prérequis

- Un serveur Linux amd64 ou arm64 (Debian, Ubuntu, Rocky, Fedora… : seul Docker compte).
- Docker Engine 24+ avec le plugin Compose v2.
- Un nom de domaine qui pointe vers le serveur (nécessaire pour HTTPS et OAuth2).
- 1 vCPU et 256 Mo libres suffisent pour un usage personnel. Le conteneur est limité à 512 Mio par défaut.

## 1. Récupérer les fichiers

L'image `ghcr.io/cyril59310/lightmail` (amd64, arm64) est publiée à chaque [release](https://github.com/cyril59310/LightMail/releases). Trois fichiers suffisent :

```bash
mkdir -p /opt/lightmail/deployments /opt/lightmail/secrets && cd /opt/lightmail
BASE=https://github.com/cyril59310/LightMail/releases/latest/download
curl -fsSLO $BASE/docker-compose.yml
curl -fsSL -o .env $BASE/default.env.example
curl -fsSL -o deployments/Caddyfile $BASE/Caddyfile     # seulement pour le Caddy fourni (étape 5)
docker compose pull
```

Le compose utilise le tag `latest`. Pour figer une version, ajoutez `LIGHTMAIL_VERSION=1.0.0` dans `.env`.

> **Depuis les sources** : clonez le dépôt, puis `docker compose -f docker-compose.yml -f docker-compose.build.yml up -d --build`.

## 2. Configurer

Renseignez au minimum ces variables dans `.env` :

| Variable | Rôle |
|---|---|
| `LIGHTMAIL_PUBLIC_URL` | URL publique exacte, sans chemin (`https://mail.example.com`). Sert aux redirections OAuth2, au cookie `Secure` et au contrôle CSRF. |
| `LIGHTMAIL_ADMIN_PASSWORD` | Mot de passe du compte `admin`, créé au **premier** démarrage seulement (10 caractères minimum). Vous pouvez le retirer ensuite. |
| `LIGHTMAIL_GOOGLE_CLIENT_ID` / `_SECRET` | Optionnel : Gmail en OAuth2 ([OAUTH.md](OAUTH.md)) |
| `LIGHTMAIL_MICROSOFT_CLIENT_ID` / `_SECRET` / `_TENANT` | Optionnel : Microsoft en OAuth2 ([OAUTH.md](OAUTH.md)) |

Toutes les variables sont commentées dans [`.env.example`](../.env.example). Chaque secret accepte une variante `*_FILE` pour les secrets Docker, par exemple `LIGHTMAIL_GOOGLE_CLIENT_SECRET_FILE=/run/secrets/google_secret`.

## 3. Générer la clé de chiffrement

```bash
docker run --rm ghcr.io/cyril59310/lightmail gen-key > secrets/master_key
sudo chown 65532:65532 secrets/master_key && sudo chmod 600 secrets/master_key
```

Cette clé chiffre les mots de passe IMAP/SMTP et les jetons OAuth2.

- Elle n'est **jamais** incluse dans les sauvegardes : gardez-en une copie hors du serveur (gestionnaire de mots de passe).
- Elle doit appartenir à l'utilisateur du conteneur (`65532`). Sinon, le démarrage échoue avec `permission denied`.
- Avec Docker *rootless* ou Podman, l'UID est décalé : `podman unshare chown 65532:65532 secrets/master_key`.

LightMail refuse de démarrer sans clé, ou avec une clé qui ne correspond pas à la base.

## 4. Démarrer

```bash
docker compose up -d
docker compose ps                 # STATUS doit passer à "healthy"
docker compose logs -f lightmail
```

Le port 8080 est publié sur `127.0.0.1` seulement. Ne passez `LIGHTMAIL_BIND_ADDRESS` à `0.0.0.0` que si le reverse proxy est sur une autre machine, et filtrez alors le port : Docker publie ses ports **en contournant le pare-feu de l'hôte** (ufw, firewalld).

### Données dans un dossier de l'hôte

Par défaut, les données sont dans le volume `lightmail-data`. Pour utiliser un dossier de l'hôte, il doit appartenir à `65532` :

```bash
sudo mkdir -p /home/docker/lightmail
sudo chown -R 65532:65532 /home/docker/lightmail && sudo chmod 700 /home/docker/lightmail
```

Dans `docker-compose.yml`, remplacez `lightmail-data:/data` par `/home/docker/lightmail:/data`.

Pour reprendre les données du volume : `docker compose down`, copiez `/var/lib/docker/volumes/lightmail_lightmail-data/_data/` dans le dossier (`sudo cp -a`), refaites le `chown -R`, puis `docker compose up -d`.

## 5. HTTPS

### Option A : Caddy fourni (le plus simple)

```bash
LIGHTMAIL_DOMAIN=mail.example.com docker compose --profile caddy up -d
```

Caddy obtient et renouvelle le certificat Let's Encrypt. Les ports 80 et 443 doivent être ouverts.

### Option B : Cloudflare Tunnel

Une connexion sortante vers Cloudflare : aucun port à ouvrir, l'IP du serveur reste cachée.

1. Dans Cloudflare : *Zero Trust › Networks › Tunnels › Create a tunnel* (type *Cloudflared*). Copiez le jeton dans `.env` : `LIGHTMAIL_TUNNEL_TOKEN=eyJh...`
2. Onglet *Public Hostname* : ajoutez `mail.example.com`, service **`HTTP`**, URL **`lightmail:8080`** (le nom du service Docker, pas `localhost`).
3. Démarrez :
   ```bash
   docker compose --profile cloudflared up -d
   docker compose logs cloudflared   # "Registered tunnel connection" ×4
   ```

Si cloudflared est installé **sur l'hôte** plutôt qu'en conteneur, n'activez pas le profil et indiquez `http://localhost:8080` comme service.

Le jeton du tunnel donne le contrôle du domaine : ne le versionnez pas, et régénérez-le (*Refresh token*) s'il a fuité.

### Option C : votre reverse proxy

Exemples fournis : [nginx](../deployments/nginx.conf), [Traefik](../deployments/traefik-labels.yml), [Caddyfile](../deployments/Caddyfile). Le proxy doit :

- transmettre `Host` et `X-Forwarded-For` (ajouté à la liste existante, comme `$proxy_add_x_forwarded_for` de nginx) ;
- **désactiver le buffering** sur `/api/v1/events` (temps réel) ;
- accepter des requêtes d'au moins 40 Mo (pièces jointes) ;
- ne pas réécrire l'en-tête `Content-Security-Policy`.

**Proxys de confiance.** LightMail ne lit `X-Forwarded-For` que pour les proxys de `LIGHTMAIL_TRUSTED_PROXIES`. La valeur par défaut, `auto`, couvre la boucle locale et les réseaux Docker reliés au conteneur : Caddy fourni, cloudflared, proxy installé sur l'hôte.

- Un proxy sur **une autre machine** s'ajoute par son adresse : `LIGHTMAIL_TRUSTED_PROXIES=auto,192.168.1.10/32`.
- Ne déclarez pas tout un réseau local : chaque machine pourrait alors choisir son IP et contourner l'anti force brute.
- La liste retenue est affichée au démarrage (`trusted_proxies`). Si toutes les connexions ont l'IP du proxy, c'est qu'il manque à cette liste.

## 6. Premier accès

1. Ouvrez `https://mail.example.com` et connectez-vous avec `admin`.
2. **Ajouter un compte**, puis choisissez le fournisseur.
3. Les messages récents apparaissent en moins d'une seconde, l'historique suit en arrière-plan.

## Utilisateurs

Les administrateurs gèrent les utilisateurs dans *Paramètres › Utilisateurs* : création, changement de rôle, suppression. Chaque action redemande leur mot de passe. Les autres utilisateurs ne gèrent que leurs propres comptes mail et réglages. Le premier utilisateur est administrateur, et il en reste toujours au moins un.

En ligne de commande :

```bash
docker compose exec lightmail lightmail user list
docker compose exec lightmail lightmail user create alice             # mot de passe lu sur l'entrée standard
docker compose exec lightmail lightmail user create bob --admin
docker compose exec lightmail lightmail user set-admin alice on       # on / off
docker compose exec -T lightmail lightmail user set-password admin <<< 'nouveau-mot-de-passe'
docker compose exec lightmail lightmail user reset-2fa alice          # désactive la double authentification
```

`set-password` et `reset-2fa` ferment toutes les sessions de l'utilisateur.

## Renommer l'application

- Nom affiché : `LIGHTMAIL_APP_NAME=MonMail` dans `.env`.
- Nom technique (binaire, image, préfixe `LIGHTMAIL_`) : `backend/internal/config/config.go` (`Prefix`), `Dockerfile`, `docker-compose.yml` et `frontend/index.html`.

## Ressources

| Variable | Défaut | Effet |
|---|---|---|
| `LIGHTMAIL_MEM_LIMIT` / `LIGHTMAIL_CPUS` | `512m` / `1.0` | Limites Docker |
| `LIGHTMAIL_GOMEMLIMIT` | `384MiB` | Limite souple du ramasse-miettes Go (à garder sous `MEM_LIMIT`) |
| `LIGHTMAIL_SYNC_INTERVAL` | `5m` | Fréquence de synchronisation, en plus d'IDLE |
| `LIGHTMAIL_SYNC_IDLE` | `true` | Une connexion IMAP IDLE par compte, pour les nouveaux messages instantanés |
| `LIGHTMAIL_IMAP_MAX_CONNS_PER_ACCOUNT` | `2` | Connexions IMAP de travail par compte (+1 pour IDLE) |
| `LIGHTMAIL_SYNC_MAX_MESSAGES_PER_FOLDER` | `0` (tout) | Nombre maximal d'en-têtes conservés par dossier |
| `LIGHTMAIL_CACHE_MAX_MB` / `LIGHTMAIL_CACHE_TTL` | `1024` / `720h` | Cache des corps de messages et des pièces jointes |
| `LIGHTMAIL_MAX_USER_UPLOADS_MB` | `500` | Quota de pièces jointes en cours de rédaction, par utilisateur (`0` = illimité, au moins `LIGHTMAIL_MAX_ATTACHMENT_MB`). Une fois atteint, les fichiers de plus d'une heure qu'aucun brouillon n'utilise sont libérés ; sinon le téléversement est refusé (`413 upload_quota`). |
