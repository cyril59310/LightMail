# Architecture

**Français** · [English](en/ARCHITECTURE.md)

Comment LightMail est construit : composants, choix techniques, données, synchronisation et envoi.

## Vue d'ensemble

```mermaid
flowchart LR
  B[Navigateur<br/>React SPA] -- HTTPS REST + SSE --> P[Reverse proxy<br/>Caddy / nginx]
  P --> L
  subgraph L[Conteneur LightMail : un binaire Go]
    API[api<br/>REST /api/v1, SSE, statiques] --> AUTH[auth<br/>sessions, CSRF, Argon2id, TOTP]
    API --> SYNC[syncer<br/>un worker par compte]
    API --> OUT[outbox<br/>file d'envoi]
    SYNC --> IMAP[imapx]
    OUT --> SMTP[smtpx]
    IMAP & SMTP --> NET[netx<br/>TLS vérifié, délais, filtre d'adresses]
    SYNC & OUT & API --> ST[(store<br/>SQLite WAL + FTS5)]
    OUT & SYNC --> BL[(blobs<br/>fichiers par SHA-256)]
    SYNC & OUT --> ACC[accounts<br/>identifiants] --> OA[oauth<br/>PKCE, jetons]
    ACC --> CR[crypto<br/>AES-256-GCM]
  end
  IMAP -- IMAPS / STARTTLS --> MS[(Serveurs de messagerie)]
  SMTP -- SMTPS / STARTTLS --> MS
  OA -- HTTPS --> IDP[Google / Microsoft]
```

| Paquet (`backend/internal/`) | Rôle |
|---|---|
| `config` | Variables d'environnement, variantes `*_FILE`, validation |
| `logging` | Journaux JSON (slog), masquage des valeurs sensibles |
| `crypto` | Trousseau AES-256-GCM : identifiant de clé, contexte lié au champ, rotation |
| `store` | SQLite (un pool écrivain, un pool lecteur), migrations embarquées, requêtes |
| `auth` | Utilisateurs, Argon2id, sessions, double authentification, anti force brute |
| `providers` | Réglages des fournisseurs connus (serveurs, méthodes d'authentification, OAuth) |
| `autoconfig` | Découverte des réglages d'une adresse, comme Thunderbird (fichier du domaine, ISPDB, MX, SRV) |
| `oauth` | Authorization Code + PKCE, validation du callback, renouvellement coordonné |
| `accounts` | Identifiants (mot de passe ou jeton frais), connexions, tests |
| `mailauth` | Identifiants transmis aux adaptateurs IMAP et SMTP |
| `netx` | Politique réseau commune : TLS vérifié, CA additionnelle, délais, filtre d'adresses |
| `imapx` / `smtpx` | Adaptateurs de protocole (go-imap v2, go-smtp) |
| `mime` | BODYSTRUCTURE, décodage, extraits, composition MIME, assainissement HTML |
| `syncer` | Synchronisation, pool de connexions, IDLE, actions sur les messages |
| `outbox` | File d'envoi persistante, annulation, envoi programmé, nouvelles tentatives, envois ambigus |
| `autoreply` | Réponses automatiques : période, listes d'expéditeurs autorisés et refusés, une réponse par expéditeur et par intervalle, listes de diffusion et messages automatiques ignorés (RFC 3834) |
| `search` | Opérateurs de recherche → SQL/FTS5 ou IMAP SEARCH |
| `events` | Temps réel (SSE), notifications, webhook |
| `blobs` | Stockage par contenu : pièces jointes, téléversements, messages sortants |
| `backup` | Sauvegarde, vérification, restauration, verrou du répertoire de données |
| `legal` | Pages publiques `/about`, `/privacy`, `/terms` |
| `metrics` | Métriques Prometheus, sans dépendance |
| `api` | Routes REST, middlewares de sécurité, OpenAPI |
| `web` | Interface compilée, embarquée dans le binaire |

## Choix techniques

| Choix | Raison |
|---|---|
| **Go**, binaire statique sans CGO | Faible empreinte, compilation croisée amd64/arm64 triviale, image distroless de ~34 Mo |
| **SQLite pur Go** (`modernc.org/sqlite`) en WAL | Aucun service externe, pas de CGO, lectures concurrentes. Un seul écrivain côté Go, pour éviter `SQLITE_BUSY` |
| **FTS5** *contentless-delete* | Recherche plein texte sans dupliquer le texte |
| **go-imap v2** | Seule bibliothèque Go maintenue avec CONDSTORE, MOVE, UIDPLUS, IDLE, ESEARCH. Son serveur en mémoire sert aux tests |
| **Server-Sent Events** plutôt que WebSocket | Le sens serveur → client suffit, traverse les proxys, reconnexion native |
| **React + Vite**, sans bibliothèque d'état ni de composants | Interface légère, liste virtualisée maison (seules les lignes visibles sont rendues) |
| **bluemonday** + post-traitement + CSP + iframe sandbox | Défense en profondeur sur le HTML des emails ([Sécurité](SECURITY.md#contenu-des-emails)) |

## Données (SQLite)

Toutes les tables métier sont rattachées à `users` : chaque utilisateur ne voit que ses données.

- `accounts` : réglages serveur, secrets **chiffrés** (`password_enc`, `oauth_access_enc`, `oauth_refresh_enc`), état de synchronisation, signature
- `folders` : dossier IMAP, rôle (inbox, sent, drafts, trash, junk, archive…), curseur de synchronisation (`uidvalidity`, `uidnext`, `highest_modseq`, `min_uid`, `max_uid`, `backfill_done`)
- `messages` : métadonnées et drapeaux, unicité `(folder_id, uid)`, `thread_id`, extrait
- `message_bodies` : corps téléchargés à la demande (purgés après `CACHE_TTL`)
- `attachments` : métadonnées issues de BODYSTRUCTURE, `blob_sha256` une fois téléchargée
- `messages_fts` : index plein texte (sujet, expéditeur, destinataires, corps)
- `labels`, `contacts` (carnet d'adresses), `auto_replies`, `auto_reply_log`
- `drafts`, `uploads`, `outbox`, `notifications`, `sessions`, `settings`, `oauth_states`, `blobs`, `meta`

Migrations : `backend/migrations/NNNN_*.sql`, appliquées au démarrage, une transaction chacune, jamais modifiées une fois publiées.

## Synchronisation IMAP

Pour chaque compte, un **worker** :

1. liste les dossiers (rôles via SPECIAL-USE, sinon noms usuels FR/EN) ;
2. synchronise chaque dossier actif :
   - `SELECT` (avec CONDSTORE si disponible). Un changement d'UIDVALIDITY vide le cache du dossier.
   - **Chemin rapide** : si UIDNEXT, EXISTS et HIGHESTMODSEQ n'ont pas bougé, rien à faire.
   - Nouveaux messages : `UID SEARCH UID n+1:*`, puis FETCH par lots (enveloppe, drapeaux, BODYSTRUCTURE, quelques en-têtes) et extraits par FETCH partiel (`BODY.PEEK[x]<0.1024>`).
   - Drapeaux : `CHANGEDSINCE` (CONDSTORE), sinon rafraîchissement complet périodique.
   - Suppressions : si `EXISTS ≠ ancien + nouveaux`, comparaison des UID serveur et locaux (pas de QRESYNC dans go-imap v2).
3. **rattrape l'historique** (backfill), du plus récent au plus ancien, lot par lot, dans un budget de temps par passage.

Toutes les écritures sont des *upserts* sur `(folder_id, uid)`, et le curseur `max_uid` est sauvegardé après chaque lot : une interruption reprend sans doublon.

- **IDLE** : une connexion dédiée par compte attend sur INBOX, relancée toutes les 25 min. Une notification synchronise l'INBOX seule, après 1,5 s de regroupement. Le polling (`SYNC_INTERVAL`) reste actif en secours.
- **Limites** : nombre global de synchronisations simultanées, nombre maximal de connexions IMAP (global et par compte), connexions inactives fermées après 90 s.
- **Erreurs** :
  - authentification refusée → plus de tentative automatique, notification ;
  - erreur réseau → délai croissant de 30 s à 15 min, avec gigue ;
  - limitation de débit détectée (`[LIMIT]`, « too many ») → au moins 10 min ;
  - tout délai réseau (60 s par défaut) est **définitif** pour la connexion concernée, ce qui détecte les coupures silencieuses.

## Envoi

1. Le message MIME est construit côté serveur : Cci jamais écrit dans les en-têtes, Message-ID sur le domaine de l'expéditeur, In-Reply-To/References pour les réponses. Il est stocké dans le blob store.
2. Une entrée `outbox` est créée, avec une échéance « maintenant + délai d'annulation » (ou l'heure d'envoi programmé).
3. Un nombre limité de workers envoie : connexion, authentification, `MAIL` / `RCPT` / `DATA`.
4. Le résultat est classé :
   - **5xx** → échec définitif, notification ;
   - **4xx**, ou erreur réseau **avant la fin de DATA** → nouvel essai (1 min, 5 min, 15 min, 1 h, 3 h), sans risque de doublon ;
   - erreur **après la fin de DATA**, ou arrêt brutal pendant l'envoi → **ambigu**, jamais renvoyé automatiquement. LightMail cherche le Message-ID dans « Envoyés » : trouvé, l'envoi est confirmé ; sinon l'utilisateur décide.
5. Après succès : drapeau `\Answered` ou `$Forwarded` sur le message d'origine, copie dans « Envoyés » si le fournisseur ne le fait pas (vérifiée par Message-ID), suppression du brouillon.

## Interface

Application React servie par le backend, avec routage par fragment (`#/…`). Elle ne parle qu'à l'API (`fetch` + jeton CSRF) et au flux SSE.

Le HTML des emails est affiché dans une `<iframe sandbox>` chargée depuis `/body.html`, jamais injecté dans la page. Les fragments cités dans les réponses sont assainis côté serveur (sans `<style>`), puis nettoyés côté client.

L'API est versionnée et décrite en OpenAPI : un client de bureau pourrait la réutiliser, ou embarquer le binaire dans une WebView.
