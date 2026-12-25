# Tests et mesures

**Français** · [English](en/TESTING.md)

Mesures du **25 décembre 2026**, sur LightMail **1.0.0**. Toutes les valeurs viennent de commandes réellement exécutées ; rien n'est extrapolé. Ce qui n'a pas pu être testé est listé à la fin.

## Environnement

| Élément | Valeur |
|---|---|
| Hôte | Windows 11 Pro, Docker Desktop 29.10.1 (VM Linux, 6 vCPU, 16 Go) |
| Conteneur LightMail | image `1.0.0` construite depuis le dépôt (33,7 Mo), limites **1 CPU / 512 Mio**, `GOMEMLIMIT=384MiB`, système de fichiers en lecture seule |
| Serveur mail de test | `cmd/devmail` (go-imap v2 en mémoire + go-smtp, en TLS), dans **un autre conteneur** du même réseau Docker |
| Outils | Go 1.27.5, Node 25.5, React 19.3, Vite 8.4, Vitest 5.1, TypeScript 7.1 |

Le serveur de test est local : les durées n'incluent **ni la latence Internet ni les limites de débit** des fournisseurs. Une synchronisation réelle sera plus lente et dépendra surtout du fournisseur.

## Tests automatisés

| Suite | Résultat |
|---|---|
| `go vet ./...` | Aucun signalement |
| `go test ./...` | **131 tests, tous au vert** |
| `go test -race ./...` (conteneur `golang:1.27`) | Tous au vert, **aucune course détectée** |
| `tsc --noEmit` (TypeScript strict) | Aucune erreur |
| `vitest` | **24 tests, tous au vert** |

### Ce que couvrent les tests Go

| Paquet | Tests | Couverture |
|---|---|---|
| `app` (bout en bout HTTP) | 23 | Routes privées sans session → 401 ; session et CSRF ; anti force brute ; callback OAuth falsifié ; parcours mail complet (synchro, lecture, HTML piégé sous CSP, pièce jointe HTML servie en `octet-stream`, recherche, envoi, Cci invisible) ; dossiers ; logo ; double authentification ; carnet d'adresses isolé par utilisateur ; fonctions réservées aux administrateurs ; gestion des utilisateurs et confirmation par mot de passe ; réponse automatique ; envoi programmé ; étiquettes, y compris sur un serveur sans mots-clés ; quota de téléversement ; flux temps réel fermé avec la session ; appareils de confiance ; politique de connexions sortantes ; changement de serveur qui exige le mot de passe |
| `store` | 13 | Migrations idempotentes, compte par défaut, upsert sans doublon, fils, FTS insensible aux accents, tri, état OAuth à usage unique, file d'envoi, contacts, étiquettes (dont protégées), quota, **rotation de clé** |
| `mime` | 12 | **22 vecteurs XSS**, images distantes et `url()` CSS bloquées, `cid:`, liens `noreferrer`, noms de fichiers piégés, BODYSTRUCTURE, décodages, jeux de caractères, composition (Cci absent, injection d'en-têtes) |
| `auth` | 9 | Argon2id, sessions (expiration, déconnexion), verrouillage, TOTP (RFC 6238) et connexion à deux facteurs, limites des re-confirmations, appareil de confiance qui échappe au verrou |
| `autoconfig` | 8 | Analyse des fichiers de configuration (clair et hôtes invalides refusés), découverte, noms de domaine internationalisés, sondage STARTTLS, destination bloquée |
| `config` | 7 | Clé obligatoire, secrets `*_FILE`, valeurs invalides refusées |
| `syncer` | 7 | Synchro initiale et backfill, changements faits par un autre client, corps à la demande, **redémarrage sans doublon**, **changement d'UIDVALIDITY**, comptes indépendants, notification IDLE, **coupure silencieuse** |
| `crypto` | 6 | Chiffrement, nonce unique, liaison au contexte, altération détectée, rotation multi-clés |
| `smtpx` | 6 | Envoi, Cci dans l'enveloppe, refus d'authentification, certificat non fiable, classement **temporaire / définitif / ambigu**, XOAUTH2 |
| `imapx` | 5 | Certificat non fiable et clair refusés, rôles des dossiers, FETCH, drapeaux, MOVE, APPEND, XOAUTH2 et jeton révoqué |
| `oauth` | 5 | Flux complet contre un faux fournisseur OIDC (**PKCE** vérifié), rejeu et CSRF du `state` refusés, contrôle des claims, **10 appels concurrents → 1 seul renouvellement**, `invalid_grant` |
| `outbox` | 5 | Copie unique dans Envoyés, annulation, nouvel essai, échec définitif, **envoi ambigu jamais renvoyé automatiquement** |
| `api` | 4 | Adresse client derrière proxy, changement de destination, type d'aperçu, limiteur de débit |
| `autoreply` | 4 | Motifs, listes autorisées et refusées, éligibilité, expéditeurs système ignorés |
| `netx` | 4 | Filtre d'adresses (métadonnées cloud, link-local, privé), certificat auto-signé refusé puis accepté avec CA, délai définitif |
| `search` | 3 | Opérateurs, dates et fuseau, **injection FTS5 inerte**, traduction en IMAP SEARCH |
| `backup`, `events`, `legal`, `logging` | 2 chacun | Sauvegarde → perte → restauration, archive piégée (`../`) refusée ; limite de flux temps réel ; pages légales ; **masquage des secrets** |
| `accounts`, `blobs` | 1 chacun | Messages d'erreur sans fuite d'information ; déduplication et identifiants malveillants |

Les tests frontend couvrent l'analyse d'adresses, la détection d'une pièce jointe oubliée, l'échappement HTML et les étiquettes.

## Performances

Méthode (`scripts/bench.sh`) : `devmail` génère N messages par compte (texte, HTML avec image de pistage, une pièce jointe sur 17, accents). `cmd/bench` ajoute les comptes par l'API réelle, chronomètre la synchronisation, puis mesure chaque requête 30 fois (p50 / p95), depuis un conteneur du même réseau. `docker stats` est relevé en continu.

« Mémoire » est la valeur de `docker stats` : elle inclut le cache de pages des fichiers SQLite. « RSS » est la mémoire résidente du processus.

### Mémoire et CPU

| Situation | Mémoire | RSS | CPU |
|---|---|---|---|
| Au repos, aucun compte | **10,6 Mio** | 23,4 Mo | 0,07 % |
| 10 000 messages, au repos après synchro | 29,9 Mio | 36,9 Mo | 0,04 % |
| 3 × 10 000 messages, au repos | 51,0 Mio | 48,6 Mo | 0,04 % |
| 100 000 messages, au repos (base de 85 Mo) | 82,0 Mio | 45,0 Mo | 0,04 % |
| Pic pendant une synchro | 30 à 82 Mio selon le volume | — | 100 % d'un cœur (limite : 1 CPU) |

Taille de la base : 8,6 Mo pour 10 000 messages, 84,9 Mo pour 100 000 (en-têtes, extraits, index plein texte).

### Synchronisation initiale

| Volume | Premiers messages visibles | Synchro complète | Débit | CPU consommé |
|---|---|---|---|---|
| 1 compte × 10 000 | 0,07 s | **1,5 s** | 6 556 msg/s | 2,4 s |
| 3 comptes × 10 000 (en parallèle) | 0,05 s | **3,3 s** | 9 217 msg/s | 5,9 s |
| 1 compte × 100 000 | 0,12 s | **16,3 s** | 6 140 msg/s | 23,9 s |

### Latence de l'API (ms, p50 / p95)

| Requête | 10 000 | 100 000 | 3 × 10 000 |
|---|---|---|---|
| Boîte unifiée, 1re page (50) | 0,8 / 1,0 | 1,0 / 1,3 | 1,0 / 2,0 |
| Pages suivantes (défilement) | 1,0 / 1,4 | 1,2 / 1,4 | 1,1 / 1,2 |
| Favoris | 0,9 / 1,1 | 1,0 / 1,3 | 0,9 / 1,2 |
| Filtre non lus | 0,8 / 1,1 | 1,1 / 1,6 | 0,9 / 1,1 |
| Plein texte « facture » | 1,5 / 2,0 | 21,1 / 22,5 | 6,8 / 7,3 |
| `from:alice` | 1,3 / 1,4 | 2,9 / 3,5 | 2,7 / 3,2 |
| `has:attachment is:unread` | 2,4 / 3,3 | 7,8 / 8,2 | 8,2 / 8,9 |
| `subject:contrat after:2025-01-01` | 1,2 / 1,8 | 2,1 / 2,7 | 2,1 / 2,6 |
| Dossiers + compteurs | 2,1 / 2,4 | 17,1 / 19,3 | 6,0 / 6,7 |
| Ouverture d'un message (corps téléchargé en IMAP) | 1,2 / 4,4 | 1,7 / 72,6 | 1,2 / 19,6 |
| Ouverture d'un message (corps en cache) | 0,7 / 0,9 | 0,7 / 0,8 | 0,7 / 0,8 |
| Document HTML assaini | 0,5 / 0,7 | 0,5 / 0,6 | 0,4 / 0,6 |

## Résilience

Mesuré avec 3 comptes de 2 000 messages.

| Scénario | Résultat |
|---|---|
| Coupure réseau silencieuse (conteneur IMAP retiré du réseau Docker) | Connexions IDLE fermées au bout de **~3 min**. Les 3 comptes passent en erreur à la synchronisation suivante (`SYNC_INTERVAL`, 5 min), avec la cause affichée. Une opération IMAP en cours, elle, échoue après `NET_TIMEOUT` (60 s), comme le vérifie le test `TestSilentNetworkOutage`. |
| Retour du réseau | **Reprise automatique en 31 s**, sans action. Aucun message perdu ni dupliqué (6 000 / 6 000). |
| Redémarrage du conteneur | Arrêt propre en 0,6 s (`stopped` journalisé), sain 5 s après le redémarrage, données conservées, aucun doublon |
| Arrêt brutal pendant un envoi | Couvert par un test : l'envoi est marqué « incertain » au redémarrage, sans renvoi automatique |

## Déploiement

Exécuté avec l'image construite depuis le dépôt et les mêmes réglages que le `docker-compose.yml` de référence :

- conteneur **healthy** en 5 s, utilisateur `65532:65532`, système de fichiers en lecture seule, `CapDrop=[ALL]`, limite de 512 Mio ;
- **aucun shell** dans l'image (`sh` et `/bin/sh` introuvables) ; `GET /` renvoie l'interface avec la CSP complète et `X-Frame-Options: DENY` ;
- **sauvegarde à chaud**, puis **vérification** : `checksumsOk`, `integrityOk` et `keyMatches` à `true` ;
- vérification avec une **mauvaise clé** : `keyMatches: false`, code de sortie 1 ;
- **restauration** refusée tant que le serveur tourne (verrou), puis réussie à l'arrêt : un utilisateur créé après la sauvegarde disparaît bien ;
- **démarrage avec une mauvaise clé** refusé avec un message explicite ;
- **rotation de clé** (`rotate-key`, 3 secrets rechiffrés), puis démarrage avec la seule nouvelle clé : healthy ;
- **image ARM64** construite (`docker buildx --platform linux/arm64`) et exécutée (`lightmail version`).

## Non testé

| Élément | Raison | Reste à faire |
|---|---|---|
| OAuth2 réel Google et Microsoft | Pas d'application OAuth ni de compte de test. Le flux est testé contre un faux fournisseur OIDC conforme (PKCE vérifié). | Créer les applications ([OAuth2](OAUTH.md)), connecter un compte Gmail et un compte Microsoft |
| Fournisseurs réels (Gmail, Outlook, Yahoo, iCloud, Fastmail…) | Pas d'identifiants de test | Ajouter un compte de chaque, vérifier dossiers spéciaux, envoi et copie dans Envoyés |
| Chemin CONDSTORE (`CHANGEDSINCE`) | Le serveur de test ne le gère pas ; seul le repli (rafraîchissement complet des drapeaux) est testé | Tester contre Dovecot ou Gmail |
| Test d'interface de bout en bout dans un navigateur | Le script Playwright de la 0.1.0 n'a pas été conservé dans le dépôt : il n'a pas été rejoué | L'ajouter au dépôt et le rejouer |
| Firefox et Safari | — | Vérification manuelle |
| Audit d'accessibilité outillé | Non réalisé (rôles ARIA, libellés et navigation clavier présents) | Audit axe ou Lighthouse |
| Charge de nombreux utilisateurs simultanés | Non mesurée : l'isolation entre utilisateurs est testée, pas la montée en charge | Banc avec plusieurs sessions simultanées |
| PostgreSQL | Non pris en charge ([Limitations](LIMITATIONS.md)) | — |

## Reproduire

```bash
cd backend && go vet ./... && go test ./...                  # tests Go
cd frontend && npm run typecheck && npm test                 # tests frontend
make test-race                                               # détecteur de courses (Docker)
bash scripts/bench.sh                                        # 1 compte × 10 000 messages
bash scripts/bench.sh 100000                                 # 1 compte × 100 000
bash scripts/bench.sh 10000 3                                # 3 comptes × 10 000
```

Sans Make, le détecteur de courses se lance ainsi depuis la racine du dépôt (sous Git Bash, préfixez la commande par `MSYS_NO_PATHCONV=1`) :

```bash
docker run --rm -v "$PWD/backend:/src" -w /src -e CGO_ENABLED=1 golang:1.27 go test -race ./...
```
