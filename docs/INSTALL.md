# Installation

## Prérequis

- Un VPS Linux (Debian, Ubuntu, Rocky, Alma, Fedora, Arch… : seul Docker est requis), amd64 ou arm64.
- Docker Engine 24+ et le plugin Docker Compose v2.
- Un nom de domaine pointant vers le VPS (indispensable pour HTTPS et pour OAuth2).
- Ressources : 1 vCPU et 256 Mo libres suffisent pour un usage personnel. La limite par défaut du conteneur est de 512 Mio.

## 1. Récupérer les fichiers d'installation

LightMail est distribué sous forme d'image Docker, `ghcr.io/cyril59310/lightmail` (amd64 et arm64), publiée à chaque [release](https://github.com/cyril59310/LightMail/releases). Il suffit de trois fichiers, joints à chaque release :

```bash
mkdir -p /opt/lightmail/deployments /opt/lightmail/secrets && cd /opt/lightmail
curl -fsSLO https://github.com/cyril59310/LightMail/releases/latest/download/docker-compose.yml
curl -fsSL -o .env.example https://github.com/cyril59310/LightMail/releases/latest/download/default.env.example
curl -fsSL -o deployments/Caddyfile https://github.com/cyril59310/LightMail/releases/latest/download/Caddyfile    # seulement pour le Caddy fourni (étape 5)
docker compose pull
```

L'image est minimale (distroless, sans shell) et s'exécute avec l'utilisateur non privilégié `65532`.

Par défaut, le compose utilise le tag `latest`. Pour figer une version et ne mettre à jour que lorsque vous le décidez, indiquez-la dans `.env` : `LIGHTMAIL_VERSION=0.3.0`.

> **Construire depuis les sources** (développement, architecture non publiée) : clonez le dépôt puis `docker compose -f docker-compose.yml -f docker-compose.build.yml up -d --build` (ou `make up-local`). L'image est construite en trois étapes : Node pour l'interface, Go pour le binaire, image finale distroless.

## 2. Configurer

```bash
cp .env.example .env
```

Variables essentielles :

| Variable | Rôle |
|---|---|
| `LIGHTMAIL_PUBLIC_URL` | URL publique exacte (`https://mail.example.com`, sans chemin). Utilisée pour les redirections OAuth2, le cookie `Secure` et le contrôle d'origine CSRF. |
| `LIGHTMAIL_ADMIN_PASSWORD` | Mot de passe du compte `admin` créé au **premier** démarrage (10 caractères minimum). Il n'est jamais réappliqué : vous pouvez le retirer ensuite. |
| `LIGHTMAIL_GOOGLE_CLIENT_ID` / `_SECRET` | Optionnel, OAuth2 Gmail ([OAUTH.md](OAUTH.md)) |
| `LIGHTMAIL_MICROSOFT_CLIENT_ID` / `_SECRET` / `_TENANT` | Optionnel, OAuth2 Microsoft ([OAUTH.md](OAUTH.md)) |

Toutes les variables sont commentées dans [`.env.example`](../.env.example). Chaque secret accepte une variante `*_FILE` (secrets Docker), par exemple `LIGHTMAIL_GOOGLE_CLIENT_SECRET_FILE=/run/secrets/google_secret`.

## 3. Générer la clé de chiffrement

```bash
docker run --rm ghcr.io/cyril59310/lightmail gen-key > secrets/master_key
sudo chown 65532:65532 secrets/master_key && sudo chmod 600 secrets/master_key   # lisible par le conteneur seul
```

(Depuis un clone du dépôt : `make secrets`, qui refuse d'écraser une clé existante.)

Le conteneur s'exécute avec l'utilisateur non privilégié `65532`, et Docker Compose monte le fichier tel quel, avec son propriétaire et ses droits de l'hôte : la clé doit donc **appartenir à `65532`** (`chmod 600` seul la rend illisible pour le conteneur, `permission denied` au démarrage). Avec Docker en mode *rootless* ou Podman, l'UID vu par le conteneur est décalé : utilisez `podman unshare chown 65532:65532 secrets/master_key` (ou l'équivalent `rootlesskit`).

La clé (32 octets aléatoires) chiffre les mots de passe IMAP/SMTP et les jetons OAuth2. Elle est montée en secret Docker (`/run/secrets/lightmail_master_key`) et **n'est jamais incluse dans les sauvegardes**. Conservez-en une copie hors du serveur (gestionnaire de mots de passe). LightMail refuse de démarrer sans clé, ou avec une clé qui ne correspond pas à la base.

## 4. Démarrer

```bash
docker compose up -d
docker compose ps        # STATUS doit passer à "healthy"
docker compose logs -f lightmail
```

Le port est publié uniquement sur `127.0.0.1:8080` (`LIGHTMAIL_BIND_ADDRESS`) : il n'est pas exposé directement sur Internet. Ne passez à `0.0.0.0` que si le reverse proxy tourne sur une autre machine, et filtrez alors le port : Docker publie ses ports **en contournant le pare-feu de l'hôte** (ufw, firewalld), qui ne protège donc pas un port publié sur toutes les interfaces.

### Données dans un dossier de l'hôte (au lieu du volume)

Par défaut, les données (base, cache, sauvegardes) sont dans le volume nommé `lightmail-data`, que Docker crée avec le bon propriétaire. Pour les placer dans un dossier de l'hôte, par exemple `/home/docker/lightmail`, ce dossier doit **appartenir à l'utilisateur du conteneur (`65532`)**, sinon le démarrage échoue avec `open /data/.lock: permission denied` :

```bash
sudo mkdir -p /home/docker/lightmail
sudo chown -R 65532:65532 /home/docker/lightmail
sudo chmod 700 /home/docker/lightmail
```

puis, dans `docker-compose.yml`, remplacez `lightmail-data:/data` par `/home/docker/lightmail:/data`. Pour reprendre des données existantes du volume : `docker compose down`, copiez le contenu de `/var/lib/docker/volumes/lightmail_lightmail-data/_data/` dans le dossier (`sudo cp -a`), refaites le `chown -R`, puis `docker compose up -d`.

## 5. HTTPS (reverse proxy)

### Option A : Caddy fourni (le plus simple)

```bash
LIGHTMAIL_DOMAIN=mail.example.com docker compose --profile caddy up -d
```

Caddy obtient et renouvelle automatiquement le certificat Let's Encrypt (ports 80 et 443 ouverts requis).

### Option B : Cloudflare Tunnel

Le tunnel est une connexion **sortante** vers Cloudflare : aucun port à ouvrir sur la box ou le pare-feu, et l'adresse IP du serveur reste cachée. Cloudflare fournit le certificat HTTPS.

1. Dans le tableau de bord Cloudflare, *Zero Trust › Networks › Tunnels › Create a tunnel* (type *Cloudflared*). Copiez le jeton affiché dans `.env` :
   ```bash
   LIGHTMAIL_TUNNEL_TOKEN=eyJh...
   ```
2. Dans l'onglet *Public Hostname* du tunnel, ajoutez `mail.example.com` avec le service **`HTTP`** et l'URL **`lightmail:8080`**. C'est le nom du service Docker : dans le conteneur cloudflared, `localhost` désigne cloudflared lui-même.
3. Démarrez :
   ```bash
   docker compose --profile cloudflared up -d
   docker compose logs cloudflared    # "Registered tunnel connection" ×4
   ```

`LIGHTMAIL_PUBLIC_URL` doit valoir `https://mail.example.com`. Le port 8080 publié sur `127.0.0.1` ne sert plus qu'à l'administration locale (`curl` de santé). Vous pouvez retirer la section `ports` du service `lightmail` : LightMail n'est alors joignable que par le tunnel.

Si cloudflared est déjà installé **sur l'hôte** (paquet, service systemd) plutôt qu'en conteneur, n'activez pas le profil et indiquez `http://localhost:8080` comme service.

L'adresse IP des visiteurs (journaux, limitation des tentatives de connexion) est transmise par cloudflared dans `X-Forwarded-For`, depuis une adresse du réseau Docker ou de la boucle locale, que `LIGHTMAIL_TRUSTED_PROXIES` accepte par défaut. Le jeton du tunnel donne le contrôle de `mail.example.com` : ne le versionnez pas, et régénérez-le (*Refresh token*) s'il a fuité.

### Option C : reverse proxy existant

Exemples fournis : [nginx](../deployments/nginx.conf), [Traefik](../deployments/traefik-labels.yml), [Caddyfile](../deployments/Caddyfile). Points importants :

- Transmettre `Host` et `X-Forwarded-For` (ajouté à la liste existante, comme `$proxy_add_x_forwarded_for` de nginx). `X-Real-IP` n'est pas lu. LightMail ne fait confiance à `X-Forwarded-For` que pour les adresses de `LIGHTMAIL_TRUSTED_PROXIES`. Par défaut (`auto`), ce sont la boucle locale et les réseaux privés auxquels le conteneur est directement relié : réseau Docker du Caddy fourni ou de cloudflared, et passerelle par laquelle un proxy installé sur l'hôte atteint le port publié. Un proxy sur **une autre machine** doit être ajouté par son adresse : `LIGHTMAIL_TRUSTED_PROXIES=auto,192.168.1.10/32`. Ne déclarez pas tout un réseau local : chaque machine de ce réseau pourrait choisir l'adresse IP vue par LightMail et contourner les limites de tentatives de connexion. La liste retenue figure dans le journal de démarrage (`trusted_proxies`). Si toutes les connexions apparaissent avec l'adresse du proxy, c'est qu'il manque à cette liste.
- **Désactiver le buffering** sur `/api/v1/events` (Server-Sent Events), sinon les mises à jour temps réel arrivent en retard.
- Autoriser des corps de requête d'au moins 40 Mo (pièces jointes).
- Ne pas réécrire les en-têtes `Content-Security-Policy` posés par LightMail.

## 6. Premier accès

1. Ouvrez `https://mail.example.com` et connectez-vous avec `admin`.
2. **Ajouter un compte** → choisissez le fournisseur.
3. La synchronisation démarre : les messages récents apparaissent en moins d'une seconde, l'historique arrive ensuite progressivement.

## Gestion des utilisateurs

La version 1 est conçue pour un usage personnel (un utilisateur, plusieurs comptes mail). Le modèle de données isole déjà chaque utilisateur. On peut ajouter des utilisateurs en ligne de commande :

```bash
docker compose exec lightmail lightmail user create alice              # utilisateur classique, mot de passe lu sur stdin
docker compose exec lightmail lightmail user create bob --admin        # administrateur
docker compose exec lightmail lightmail user set-admin alice on        # donner (on) ou retirer (off) le rôle administrateur
docker compose exec lightmail lightmail user list                      # utilisateurs et rôles
docker compose exec -T lightmail lightmail user set-password admin <<< 'nouveau-mot-de-passe'
docker compose exec lightmail lightmail user reset-2fa alice           # désactiver la double authentification
```

`set-password` et `reset-2fa` ferment toutes les sessions de l'utilisateur.

**Rôles.** Le premier utilisateur est toujours administrateur. Les administrateurs voient l'état du système et les métriques, changent le logo et gèrent les utilisateurs dans *Paramètres › Utilisateurs* : création (avec ou sans rôle administrateur), changement de rôle, suppression. Chacune de ces actions redemande votre mot de passe. Les utilisateurs classiques ne gèrent que leurs propres comptes mail et paramètres. Il reste toujours au moins un administrateur.

## Renommer l'application

- Nom affiché : `LIGHTMAIL_APP_NAME=MonMail` dans `.env`.
- Nom technique : le binaire, l'image et le préfixe des variables (`LIGHTMAIL_`) sont centralisés dans `backend/internal/config/config.go` (`Prefix`), `Dockerfile`, `docker-compose.yml` et `frontend/index.html`.

## Paramètres de ressources

| Variable | Défaut | Effet |
|---|---|---|
| `LIGHTMAIL_MEM_LIMIT` / `LIGHTMAIL_CPUS` | `512m` / `1.0` | Limites Docker |
| `LIGHTMAIL_GOMEMLIMIT` | `384MiB` | Limite souple du ramasse-miettes Go (à garder sous `MEM_LIMIT`) |
| `LIGHTMAIL_SYNC_INTERVAL` | `5m` | Fréquence de synchronisation (en complément d'IDLE) |
| `LIGHTMAIL_SYNC_IDLE` | `true` | Une connexion IMAP IDLE par compte pour les nouveaux messages instantanés |
| `LIGHTMAIL_IMAP_MAX_CONNS_PER_ACCOUNT` | `2` | Connexions IMAP de travail par compte (+1 pour IDLE) |
| `LIGHTMAIL_SYNC_MAX_MESSAGES_PER_FOLDER` | `0` (tout) | Limite d'en-têtes conservés par dossier |
| `LIGHTMAIL_CACHE_MAX_MB` / `LIGHTMAIL_CACHE_TTL` | `1024` / `720h` | Cache des pièces jointes et des corps de messages |
| `LIGHTMAIL_MAX_USER_UPLOADS_MB` | `500` | Quota de pièces jointes téléversées par utilisateur (brouillons en cours), `0` = illimité. Une fois le quota atteint, les téléversements de plus d'une heure qu'aucun brouillon n'utilise sont libérés ; sinon l'envoi d'un fichier est refusé (`413 upload_quota`). Doit être au moins égal à `LIGHTMAIL_MAX_ATTACHMENT_MB` |
