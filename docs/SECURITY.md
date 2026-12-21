# Sécurité

## Modèle de menace (résumé)

| Menace | Mesures |
|---|---|
| Email malveillant (XSS, pistage, phishing technique) | Assainissement bluemonday + réécriture des images, CSP `script-src 'none'` dédiée, iframe `sandbox` sans `allow-scripts`, images distantes bloquées par défaut, pièces jointes jamais rendues dans l'origine |
| Vol de session / CSRF | Cookie `HttpOnly`, `SameSite=Lax`, `Secure` en HTTPS ; jeton CSRF par session (`X-CSRF-Token`) ; contrôle `Origin` et `Sec-Fetch-Site` ; corps JSON obligatoire |
| Force brute sur la connexion | Argon2id, verrouillage progressif par IP et par identifiant, réponse identique pour un utilisateur inexistant |
| Fuite de secrets (base, sauvegarde, journaux) | Chiffrement AES-256-GCM au repos lié au contexte, clé hors base et hors sauvegarde, masquage dans les journaux, aucune donnée sensible dans l'interface |
| Interception réseau vers les serveurs mail | TLS obligatoire (pas de clair), vérification du certificat et du nom d'hôte, TLS ≥ 1.2, CA additionnelle explicite au lieu d'un contournement |
| Détournement des identifiants mail par une session volée | Changer l’hôte, le port ou le certificat CA d’un compte exige de **ressaisir le mot de passe du compte mail**, testé sur le nouveau serveur : le mot de passe stocké n’est jamais envoyé à une nouvelle destination. Les hôtes et le certificat CA d’un compte OAuth2 ne peuvent pas être changés (les jetons appartiennent aux serveurs du fournisseur). Le passage TLS ↔ STARTTLS sur le même hôte et le même port reste libre. Chaque changement est journalisé (`account servers changed`, avec l’IP). |
| SSRF via les paramètres de compte | Filtrage de l'adresse IP réelle **au moment de la connexion** (résiste au DNS rebinding) : link-local et métadonnées cloud toujours refusées ; réseaux privés et boucle locale réservés par défaut aux comptes des administrateurs (`BLOCK_PRIVATE_NETWORKS=admins`, ou `true`/`false`), statut relu à chaque connexion. Les échecs avant identification du serveur mail (connexion, TLS, accueil) sont résumés à l'utilisateur sans citer la réponse reçue ni les noms du certificat (détail dans les journaux). Tests de connexion et découverte automatique limités à 10 d'affilée puis 1 toutes les 30 s par utilisateur (`429 rate_limited`) : pas de balayage de ports ni de relais de force brute vers d'autres serveurs mail. Le serveur ne télécharge jamais d'URL issue d'un email. |
| Compromission du conteneur | Image distroless sans shell, utilisateur 65532, système de fichiers en lecture seule, `cap_drop: ALL`, `no-new-privileges`, aucun socket Docker monté |
| Fichiers malveillants / traversée de chemin | Fichiers stockés sous leur SHA-256 (le nom fourni n'atteint jamais le système de fichiers), noms assainis (séparateurs, caractères de contrôle, inversions bidirectionnelles), archives de restauration validées entrée par entrée |

## Contenu des emails

Les emails sont traités comme des données non fiables :

1. **Serveur** : `bluemonday` (politique UGC étendue aux attributs de présentation) retire scripts, gestionnaires d'événements, formulaires, `iframe`/`object`/`embed`, `svg`, `math`, `meta`, `base`, `link` et URL `javascript:`/`vbscript:`/`data:text/html`. Seules les images `data:` matricielles (png, jpeg, gif, webp, bmp) sont conservées. Une seconde passe réécrit `cid:` vers l'endpoint local et retire les images `http(s)` tant que l'utilisateur ne les a pas autorisées. Elle compte aussi les contenus distants bloqués, y compris les `url()` CSS.
2. **Endpoint `/api/v1/messages/{id}/body.html`** : en-tête CSP `default-src 'none'; script-src 'none'; img-src 'self' data:` (plus `https:` seulement avec `?remote=1`), `form-action 'none'`, `base-uri 'none'`, `frame-ancestors 'self'`, directive `sandbox`.
3. **Navigateur** : `<iframe sandbox="allow-same-origin allow-popups allow-popups-to-escape-sandbox">`. Sans `allow-scripts`, aucun script ne peut s'exécuter, même en cas de faille de l'assainisseur. Liens en `target=_blank` avec `rel="noreferrer"`, référent supprimé (`Referrer-Policy: no-referrer`).
4. **Pièces jointes** : servies en `application/octet-stream` + `Content-Disposition: attachment`, avec `X-Content-Type-Options: nosniff` et CSP `sandbox`. Seules les images matricielles peuvent s'afficher en ligne (images `cid:`).
5. **Éditeur de rédaction** : il tourne dans la page de l’application, hors de l’iframe. Tout fragment issu d’un email reçu (citation de réponse, brouillon repris, signature) passe par une politique dédiée : aucun bloc `<style>`, et les attributs `style` ne gardent qu’une liste blanche de propriétés de mise en forme (couleurs, polices, marges, bordures…). `position`, `z-index`, `transform`, `display` et les autres propriétés de positionnement sont retirées. Le navigateur refait ce nettoyage avant d’insérer le fragment (`cleanFragment`), et la zone d’édition (`contain: paint`) confine et rogne tout élément qui chercherait à en sortir. Un email ne peut donc pas dessiner un faux écran par-dessus l’interface.

Les tests couvrent 22 vecteurs XSS connus, l'endpoint HTML de bout en bout et une pièce jointe HTML piégée (`internal/mime/mime_test.go`, `internal/app/e2e_test.go`).

## Authentification à l'interface

- Mots de passe : Argon2id (m = 19 Mio, t = 2, p = 1, paramètres alternatifs recommandés par OWASP), 10 caractères minimum. Deux hachages concurrents au plus, mémoire rendue au système 2 s après le dernier hachage (une seule collecte complète par rafale de tentatives, pas une par tentative).
- Sessions : jeton aléatoire de 256 bits dans le cookie, seul son SHA-256 est stocké. Expiration après 7 jours d'inactivité, 30 jours maximum (configurables). Changer de mot de passe ferme les autres sessions. *Déconnecter toutes les sessions* est disponible. Le flux d'événements temps réel (`/events`) d'une session révoquée depuis l'interface est fermé aussitôt ; il revérifie aussi sa session toutes les 25 s, ce qui couvre les révocations en ligne de commande et l'expiration. 16 flux au plus par utilisateur : au-delà, le plus ancien est fermé.
- Anti force brute : par IP, 10 échecs puis verrouillage doublant de 1 min à 1 h ; par identifiant, 5 échecs puis 30 s à 15 min.
  - **Appareils de confiance** (cookies d'appareil, recommandation OWASP) : une connexion réussie dépose un cookie `lm_device` signé (HMAC-SHA256, clé dérivée de la clé maître), lié à l'utilisateur, valable 180 jours et renouvelé à chaque connexion (`HttpOnly`, `SameSite=Strict`, envoyé à `/api/v1/auth/login` uniquement). Une connexion qui le présente pour le même utilisateur n'est soumise qu'au compteur de cet appareil (mêmes seuils), pas aux verrous par IP et par identifiant : un attaquant qui verrouille un compte bloque les nouveaux navigateurs, pas le navigateur habituel de son titulaire. Le cookie ne remplace ni le mot de passe ni la double authentification ; une rotation de la clé maître l'invalide.
  - **Re-confirmations** d'un utilisateur connecté (changement de mot de passe, activation et désactivation de la double authentification, codes de secours, administration des utilisateurs) : compteur propre à l'utilisateur, mêmes seuils, distinct des verrous de connexion. Une session volée ne permet pas de deviner le mot de passe, et des échecs de connexion provoqués par un tiers n'empêchent pas le titulaire de gérer son compte. Un mot de passe correct ne remet pas ce compteur à zéro, pour qu'il ne serve pas à relancer les essais du code qui suit.
  - L'adresse client vient de `X-Forwarded-For` seulement si le proxy figure dans `TRUSTED_PROXIES`. La liste est lue de droite à gauche et la première adresse qui n'est pas un proxy de confiance est retenue : les entrées écrites par le client lui-même sont ignorées. `X-Real-IP` n'est jamais lu. Par défaut (`auto`), seuls la boucle locale et les réseaux privés directement reliés à la machine (réseau Docker du proxy) sont de confiance, pas tous les réseaux privés : une autre machine du réseau local ne peut pas se faire passer pour une nouvelle adresse à chaque essai.
- Double authentification (TOTP, RFC 6238 : HMAC-SHA1, pas de 30 s, 6 chiffres, ±1 pas de tolérance), activable par chaque utilisateur dans *Paramètres › Sécurité*. Le code n’est demandé qu’après un mot de passe correct ; un code déjà accepté ne peut pas être rejoué ; les codes erronés comptent dans l’anti force brute. 10 codes de secours à usage unique (~50 bits chacun), stockés hachés (SHA-256). L’activation ferme les autres sessions ; la désactivation exige le mot de passe et un code. En cas de perte : `lightmail user reset-2fa <nom>` (ferme aussi toutes les sessions).
- Rôles : seuls les administrateurs accèdent à l'état du système (`/status`), aux métriques par session (`/metrics` ; le jeton `LIGHTMAIL_METRICS_TOKEN` reste valable), au logo et à la gestion des rôles (`/users`) ; un utilisateur classique reçoit `403` (test automatique). Le dernier administrateur ne peut pas perdre son rôle. Créer un utilisateur, changer un rôle ou supprimer un utilisateur redemande le mot de passe de l’administrateur (`confirmPassword`, compteur des re-confirmations) : une session d’administrateur volée ne permet pas d’installer un second administrateur, qui survivrait au changement de mot de passe et à la déconnexion de toutes les sessions. Les refus sont journalisés (`administration refused: wrong password`).
- Aucune page de création de compte non authentifiée : le premier administrateur vient de `LIGHTMAIL_ADMIN_PASSWORD` ou de la ligne de commande.
- Toutes les routes `/api/v1` hors `health`, `auth/login`, `auth/me`, `branding/logo` (lecture) et `openapi.yaml` exigent une session (test automatique de toutes les routes privées). Chaque ressource est filtrée par utilisateur (test d'isolation inter-utilisateurs).

## En-têtes HTTP

`Content-Security-Policy` stricte (`script-src 'self'`, `frame-ancestors 'none'`, `object-src 'none'`…), `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, `Cross-Origin-Opener-Policy` et `Cross-Origin-Resource-Policy: same-origin`, `Permissions-Policy` restrictive, `Strict-Transport-Security` si l'URL publique est en HTTPS, `Cache-Control: no-store` sur l'API.

## Secrets

| Secret | Stockage |
|---|---|
| Clé maître | Secret Docker (`secrets/master_key`, montée en lecture seule), jamais en base ni dans les sauvegardes |
| Mots de passe IMAP/SMTP | `accounts.password_enc` : AES-256-GCM, contexte `account:<id>:password` |
| Jetons OAuth2 | `accounts.oauth_access_enc` / `oauth_refresh_enc` : AES-256-GCM, contextes distincts |
| `code_verifier` PKCE | `oauth_states.verifier_enc`, chiffré, à usage unique, 10 min |
| Secrets clients OAuth2 | Variables d'environnement ou fichiers `*_FILE`, séparés des jetons utilisateurs |
| Mot de passe de l'interface | Hachage Argon2id |
| Secret TOTP (double authentification) | `users.totp_secret_enc` : AES-256-GCM, contexte `user:<id>:totp`, inclus dans la rotation de clé |
| Codes de secours | Hachages SHA-256 dans `users.totp_recovery` |

Format des valeurs chiffrées : `v1.<id de clé>.<base64url(nonce‖chiffré)>`. Le **contexte** (table, ligne, champ) est passé en données authentifiées : une valeur copiée vers un autre compte ou un autre champ ne se déchiffre pas. Au démarrage, un marqueur chiffré vérifie que la clé configurée correspond à la base ; sinon le démarrage est refusé avec un message explicite.

**Journaux** : les attributs dont le nom évoque un secret (`password`, `token`, `secret`, `code`, `cookie`…) sont remplacés par `[REDACTED]`, et les motifs `Bearer …`, `access_token=…` et autres sont masqués dans les messages d'erreur. Les URL sont journalisées sans leur chaîne de requête (les codes OAuth n'y apparaissent donc jamais). Un test vérifie, sur un parcours complet, l'absence du mot de passe IMAP, du mot de passe admin, du jeton CSRF et du cookie de session dans les journaux.

## Rotation de la clé maître

```bash
NEW=$(docker run --rm ghcr.io/cyril59310/lightmail gen-key)
OLD=$(cat secrets/master_key)
docker compose stop lightmail
docker compose run --rm --no-deps -e LIGHTMAIL_MASTER_KEY_FILE= \
  -e LIGHTMAIL_MASTER_KEY="$NEW" -e LIGHTMAIL_MASTER_KEY_OLD="$OLD" lightmail rotate-key
echo "$NEW" | sudo tee secrets/master_key >/dev/null   # garde le propriétaire 65532
docker compose up -d
```

`rotate-key` rechiffre tous les secrets avec la nouvelle clé dans une transaction unique et refuse de s'exécuter si le serveur tourne (verrou du répertoire de données). Les sauvegardes antérieures restent liées à l'**ancienne** clé : conservez-la tant que vous gardez ces sauvegardes.

## Recommandations d'exploitation

- Exposer LightMail uniquement derrière HTTPS (le compose publie le port 8080 sur `127.0.0.1` seulement ; `LIGHTMAIL_BIND_ADDRESS=0.0.0.0` l’expose au réseau en contournant le pare-feu de l’hôte, à réserver à un proxy distant avec filtrage du port).
- Garder `LIGHTMAIL_BLOCK_PRIVATE_NETWORKS=admins` (par défaut) ; passer à `true` si aucun serveur mail local (Bridge, LAN) n'est nécessaire, et n'utiliser `false` que si tous les utilisateurs sont de confiance.
- Mettre à jour l'image régulièrement ([UPGRADE.md](UPGRADE.md)).
- Ne jamais commiter `.env` ni `secrets/` (déjà dans `.gitignore`).
- Chiffrer les sauvegardes hors site (elles contiennent les métadonnées et les corps de messages en cache).

## Limites de sécurité connues

- Le contenu en cache (en-têtes, corps téléchargés, pièces jointes) est stocké **en clair** dans le volume de données, comme dans un client lourd. Protégez le disque (chiffrement du volume ou du VPS) si nécessaire.
- Les feuilles de style des emails restent actives dans l'iframe isolée, ce qui n'a pas d'impact hors de l'iframe.
