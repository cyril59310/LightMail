# Mise à jour

**Français** · [English](en/UPGRADE.md)

Passer à une nouvelle version de LightMail, et revenir en arrière si besoin.

## Procédure

```bash
cd /opt/lightmail
docker compose exec lightmail lightmail backup                    # 1. sauvegarde préalable
docker compose cp lightmail:/data/backups ./backups-avant-maj     #    copie hors du conteneur
docker compose pull lightmail                                     # 2. nouvelle image
docker compose up -d                                              # 3. redémarrage (migrations automatiques)
docker compose ps                                                 # 4. STATUS : healthy
```

- Si vous avez figé la version (`LIGHTMAIL_VERSION=…` dans `.env`), changez-la avant l'étape 2.
- Lisez les notes de la [release](https://github.com/cyril59310/LightMail/releases) et, plus bas, les [changements à vérifier](#changements-à-vérifier).
- Le `docker-compose.yml` évolue rarement : comparez-le à celui joint à la release.

**Depuis les sources** : remplacez l'étape 2 par `git pull && docker compose -f docker-compose.yml -f docker-compose.build.yml build`.

### Ce qui se passe au redémarrage

- Les migrations (`backend/migrations/NNNN_*.sql`) s'appliquent dans l'ordre, chacune dans sa transaction. Une migration en échec est annulée et bloque le démarrage : la base reste intacte.
- L'arrêt est propre : les requêtes en cours se terminent (15 s maximum) et les envois SMTP déjà commencés aboutissent. `stop_grace_period` vaut 30 s.
- Un envoi coupé par un arrêt brutal est marqué « incertain », jamais renvoyé automatiquement.

## Revenir en arrière

Les migrations ne s'annulent pas. Restaurez la sauvegarde faite avant la mise à jour :

```bash
docker compose stop lightmail
# dans .env : LIGHTMAIL_VERSION=<version précédente>
docker compose pull lightmail
docker compose run --rm --no-deps lightmail restore /data/backups/<sauvegarde>.tar.gz
docker compose start lightmail
```

`restore` refuse une sauvegarde dont le schéma est plus récent que la version installée.

## Vérifier la version

```bash
docker compose exec lightmail lightmail version
docker compose exec lightmail lightmail migrate     # version du schéma
```

Elle est aussi affichée dans *Paramètres › À propos*.

## Changements à vérifier

À contrôler si votre `.env` ou votre `docker-compose.yml` vient d'une ancienne version (préversions 0.x et 1.0.0-rc).

| Réglage | Avant | Maintenant | À faire |
|---|---|---|---|
| `LIGHTMAIL_BLOCK_PRIVATE_NETWORKS` | `false` dans l'ancien `.env.example` : tous les utilisateurs joignent le réseau local | `admins` : seuls les comptes des administrateurs le joignent (Proton Bridge, `127.0.0.1`…) | Passez à `admins` si l'instance a plusieurs utilisateurs |
| Port publié (`LIGHTMAIL_BIND_ADDRESS`) | 8080 sur toutes les interfaces, en HTTP clair, malgré le pare-feu | `127.0.0.1` seulement | Reprenez le `docker-compose.yml` de la release. Proxy sur une autre machine : `LIGHTMAIL_BIND_ADDRESS=0.0.0.0` et filtrez le port |
| `LIGHTMAIL_TRUSTED_PROXIES` | Tous les réseaux privés : n'importe quelle machine du LAN pouvait falsifier son IP | `auto` (boucle locale et réseaux reliés au conteneur) | Passez à `auto`, et ajoutez votre proxy distant (`auto,192.168.1.10/32`) |
| `X-Real-IP` | Lu | Ignoré | Le proxy doit envoyer `X-Forwarded-For` |
| API d'administration des utilisateurs | — | `POST /users`, `PATCH` et `DELETE /users/{id}` exigent `confirmPassword` | Adaptez vos scripts. La ligne de commande `lightmail user …` n'est pas concernée |

## Image multi-architecture

L'image publiée couvre amd64 et arm64. Pour votre propre registre :

```bash
docker buildx build --platform linux/amd64,linux/arm64 -t registre/lightmail:1.0.0 --push .
```

Le binaire est compilé en Go pur, sans émulation : seule l'image finale dépend de l'architecture.
