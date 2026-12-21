# Développement sous Windows (sans Docker)

Tout passe par une seule commande à la racine du dépôt : **`.\dev <commande>`** (fichier [dev.cmd](../dev.cmd), qui lance [scripts/dev.ps1](../scripts/dev.ps1)). Elle fonctionne depuis PowerShell, l'invite de commandes ou le terminal de VS Code, sans réglage de la stratégie d'exécution PowerShell.

## Prérequis

| Outil | Installation |
|---|---|
| Go (version de `backend/go.mod`) | `winget install GoLang.Go` |
| Node.js 22 ou plus récent | `winget install OpenJS.NodeJS` |
| Git | `winget install Git.Git` |

Docker, Make et Git Bash ne sont **pas** nécessaires.

## Première installation

```powershell
.\dev setup
```

Cette commande :

1. vérifie que Go et Node sont installés ;
2. crée `.env` depuis `.env.example` s'il n'existe pas, déjà réglé pour le local (`LIGHTMAIL_PUBLIC_URL=http://localhost:8080`, journaux en texte) ;
3. crée le dossier `data\` ;
4. génère la clé de chiffrement `secrets\master_key` si elle n'existe pas ;
5. installe les dépendances npm et Go.

Ce qui existe déjà (`.env`, `data\`, `secrets\master_key`) n'est jamais écrasé.

Renseignez ensuite au minimum `LIGHTMAIL_ADMIN_PASSWORD` dans `.env` (10 caractères minimum) : le compte `admin` est créé au premier démarrage s'il n'y a encore aucun utilisateur.

## Lancer l'application

```powershell
.\dev start
```

Lance le backend (API sur `127.0.0.1:8080`) **et** l'interface Vite avec rechargement à chaud dans le même terminal. Ouvrez **http://localhost:5173**. `Ctrl+C` arrête les deux (répondez `O` si l'invite de commandes demande « Terminer le programme de commandes ? »).

Une modification du code React est appliquée immédiatement. Après une modification du code Go, relancez `.\dev start` (la recompilation est incrémentale, quelques secondes).

Autres façons de lancer :

| Commande | Effet |
|---|---|
| `.\dev backend` | Backend seul, pour garder Vite ouvert dans un autre terminal pendant qu'on relance le Go |
| `.\dev frontend` | Interface Vite seule (http://localhost:5173), avec un backend lancé par ailleurs |
| `.\dev serve` | Construit l'interface, l'intègre au binaire et lance l'application complète comme en production, à l'URL de `.env` (http://localhost:8080) |

## Variables d'environnement et données

Chaque commande lit **`.env`** et utilise :

| Élément | Valeur en local |
|---|---|
| Base SQLite, cache, sauvegardes | `data\` (`LIGHTMAIL_DATA_DIR`) |
| Clé de chiffrement | `secrets\master_key` (`LIGHTMAIL_MASTER_KEY_FILE`) |
| Adresse d'écoute | `127.0.0.1:8080` (`LIGHTMAIL_LISTEN`), non exposée au réseau |

Ces valeurs ne s'appliquent que si `.env` ne les définit pas. Le même `.env`, `data\` et `secrets\` servent aussi à Docker Compose : une base créée avec Docker s'ouvre en local, et inversement.

Une variable déjà définie dans le terminal est prioritaire sur `.env`, pour changer un réglage le temps d'un lancement :

```powershell
$env:LIGHTMAIL_LOG_LEVEL = 'debug'; .\dev start
```

### URL publique en mode Vite

Le serveur refuse les requêtes dont l'en-tête `Origin` diffère de `LIGHTMAIL_PUBLIC_URL` (protection CSRF). Avec `.\dev start` et `.\dev backend`, l'interface est servie par Vite : l'URL publique est donc forcée à `http://localhost:5173`. Pour une autre valeur, définissez `LIGHTMAIL_DEV_PUBLIC_URL` dans `.env`.

`.\dev serve` utilise `LIGHTMAIL_PUBLIC_URL` de `.env` tel quel.

### OAuth Google et Microsoft en local

Les URI de redirection dépendent de l'URL publique. Déclarez dans les consoles Google et Microsoft (voir [OAUTH.md](OAUTH.md)) celles des modes que vous utilisez :

- `.\dev start` : `http://localhost:5173/api/v1/oauth/google/callback` et `.../microsoft/callback`
- `.\dev serve` : `http://localhost:8080/api/v1/oauth/google/callback` et `.../microsoft/callback`

## Serveur de messagerie de test

```powershell
.\dev mail          # 2 comptes de 2000 messages
.\dev mail 10000    # 10 000 messages par compte
```

Lance des serveurs IMAPS et SMTPS en mémoire, remplis de messages générés (pièces jointes, images de pistage, accents). Un nouveau message arrive pour `dev1` toutes les 60 secondes. À utiliser dans un second terminal, puis dans l'application, **Ajouter un compte** → serveur personnalisé :

| Champ | Valeur |
|---|---|
| Adresse | `dev1@devmail.test` (ou `dev2@…`) |
| Mot de passe | `devmail-pass-1` |
| IMAP | `127.0.0.1`, port `1993`, TLS |
| SMTP | `127.0.0.1`, port `1465`, TLS |
| Certificat CA | contenu de `data\devmail-ca.pem` |

Le certificat est régénéré à chaque lancement : après un redémarrage de `.\dev mail`, mettez à jour le CA du compte. Les messages sont en mémoire et repartent de zéro.

Pour joindre `127.0.0.1`, ajoutez le compte avec un administrateur (`LIGHTMAIL_BLOCK_PRIVATE_NETWORKS=admins`, valeur par défaut) ou passez la variable à `false`.

## Commandes de maintenance

`.\dev cli` exécute le binaire `lightmail` avec la même configuration que le serveur :

```powershell
.\dev cli user list
.\dev cli user create alice          # mot de passe demandé
.\dev cli user set-password admin
.\dev cli backup                     # archive dans data\backups\
.\dev cli verify-backup data\backups\<fichier>.tar.gz
.\dev cli migrate
.\dev cli help
```

`restore` et `rotate-key` demandent que le serveur soit arrêté.

## Tests et construction

| Commande | Effet |
|---|---|
| `.\dev test` | `go vet`, tests Go, vérification TypeScript, tests Vitest |
| `.\dev build` | Construit `bin\lightmail.exe` avec l'interface intégrée |
| `.\dev clean` | Supprime `bin\`, `frontend\dist` et l'interface intégrée (`data\` est conservé) |

Les tests avec le détecteur de concurrence (`go test -race`) demandent CGO et un compilateur C ; ils tournent dans la CI de release.

## Réinitialiser l'environnement local

Arrêtez le serveur, puis supprimez `data\` pour repartir d'une base vide. Ne supprimez `secrets\master_key` qu'avec `data\` : sans la clé, les identifiants stockés dans la base sont illisibles.

## Dépannage

| Symptôme | Cause et solution |
|---|---|
| `secrets\master_key introuvable` | Lancez `.\dev setup` |
| `Only one usage of each socket address` | Un autre LightMail (ou le conteneur Docker) occupe le port 8080 : arrêtez-le (`docker compose down`) |
| Requêtes refusées (403) dans l'interface | L'URL ouverte ne correspond pas à l'URL publique : ouvrez http://localhost:5173 avec `.\dev start`, l'URL de `.env` avec `.\dev serve` |
| Pas de connexion après le premier démarrage | `LIGHTMAIL_ADMIN_PASSWORD` était vide : `.\dev cli user create admin --admin` |
| Accents illisibles dans la console | `chcp 65001` avant la commande |
