# Sécurité

**Français** · [English](en/SECURITY.md)

Comment LightMail protège les comptes, les secrets et l'interface, et ce qu'il ne protège pas.

## Modèle de menace

| Menace | Mesures |
|---|---|
| Email malveillant (XSS, pistage, faux écran) | HTML assaini (bluemonday), CSP `script-src 'none'` dédiée, iframe `sandbox` sans scripts, images distantes bloquées par défaut, pièces jointes jamais rendues dans l'origine |
| Vol de session, CSRF | Cookie `HttpOnly`, `SameSite=Lax`, `Secure` en HTTPS ; jeton CSRF par session (`X-CSRF-Token`) ; contrôle d'`Origin` et de `Sec-Fetch-Site` ; corps JSON obligatoire |
| Force brute sur la connexion | Argon2id, verrouillage progressif par IP et par identifiant, réponse identique pour un utilisateur inexistant, appareils de confiance |
| Fuite de secrets (base, sauvegarde, journaux) | AES-256-GCM lié au contexte, clé hors base et hors sauvegarde, masquage dans les journaux |
| Interception vers les serveurs mail | TLS obligatoire (≥ 1.2), certificat et nom d'hôte vérifiés, CA additionnelle explicite plutôt qu'un contournement |
| Détournement des identifiants mail par une session volée | Voir [Comptes mail](#comptes-mail) |
| SSRF via les réglages de compte | Voir [Connexions sortantes](#connexions-sortantes) |
| Compromission du conteneur | Image distroless sans shell, utilisateur 65532, système de fichiers en lecture seule, `cap_drop: ALL`, `no-new-privileges`, pas de socket Docker |
| Fichiers piégés, traversée de chemin | Fichiers stockés sous leur SHA-256 (le nom fourni n'atteint jamais le disque), noms assainis (séparateurs, caractères de contrôle, inversions bidi), archives de restauration validées entrée par entrée |

## Contenu des emails

Les emails sont traités comme des données non fiables, en cinq couches :

1. **Assainissement côté serveur** (`bluemonday`, politique UGC étendue aux attributs de présentation).
   - Retirés : scripts, gestionnaires d'événements, formulaires, `iframe`/`object`/`embed`, `svg`, `math`, `meta`, `base`, `link`, URL `javascript:`, `vbscript:` et `data:text/html`.
   - Conservées : les images `data:` matricielles (png, jpeg, gif, webp, bmp).
   - Une seconde passe réécrit `cid:` vers l'endpoint local, retire les images `http(s)` non autorisées et compte les contenus distants bloqués, `url()` CSS compris.
2. **Endpoint `/api/v1/messages/{id}/body.html`** : CSP `default-src 'none'; script-src 'none'; img-src 'self' data:` (plus `https:` seulement avec `?remote=1`), `form-action 'none'`, `base-uri 'none'`, `frame-ancestors 'self'`, directive `sandbox`.
3. **Navigateur** : `<iframe sandbox="allow-same-origin allow-popups allow-popups-to-escape-sandbox">`. Sans `allow-scripts`, aucun script ne s'exécute, même si l'assainisseur avait une faille. Liens en `target=_blank` avec `rel="noreferrer"`, `Referrer-Policy: no-referrer`.
4. **Pièces jointes** : servies en `application/octet-stream` avec `Content-Disposition: attachment`, `X-Content-Type-Options: nosniff` et CSP `sandbox`. Seules les images matricielles s'affichent en ligne (images `cid:`).
5. **Éditeur de rédaction** : il tourne dans la page, hors de l'iframe. Tout fragment issu d'un email (citation, brouillon repris, signature) passe par une politique dédiée :
   - pas de bloc `<style>` ;
   - attributs `style` limités à une liste blanche (couleurs, polices, marges, bordures…) : `position`, `z-index`, `transform`, `display` et autres propriétés de positionnement sont retirées ;
   - le navigateur refait ce nettoyage (`cleanFragment`), et la zone d'édition (`contain: paint`) rogne tout ce qui chercherait à en sortir.

   Un email ne peut donc pas dessiner un faux écran par-dessus l'interface.

Les tests couvrent 22 vecteurs XSS connus, l'endpoint HTML de bout en bout et une pièce jointe HTML piégée (`internal/mime/mime_test.go`, `internal/app/e2e_test.go`).

## Connexion à l'interface

### Mots de passe et sessions

- **Mots de passe** : Argon2id (m = 19 Mio, t = 2, p = 1, paramètres OWASP), 10 caractères minimum. Deux hachages simultanés au plus ; la mémoire est rendue au système 2 s après le dernier.
- **Sessions** : jeton aléatoire de 256 bits, seul son SHA-256 est stocké. Expiration après 7 jours d'inactivité, 30 jours au maximum (configurable).
- Changer de mot de passe ferme les autres sessions. *Déconnecter toutes les sessions* est disponible, et chaque session active peut être fermée individuellement.
- **Temps réel** : le flux `/events` d'une session révoquée est fermé aussitôt. Il revérifie sa session toutes les 25 s (révocation en ligne de commande, expiration). 16 flux au plus par utilisateur.

### Anti force brute

- **Par IP** : 10 échecs, puis verrouillage doublant de 1 min à 1 h.
- **Par identifiant** : 5 échecs, puis 30 s à 15 min.
- **Appareils de confiance** (recommandation OWASP) : une connexion réussie dépose un cookie `lm_device` signé (HMAC-SHA256, clé dérivée de la clé maître), lié à l'utilisateur, valable 180 jours.
  - Cookie `HttpOnly`, `SameSite=Strict`, envoyé à `/api/v1/auth/login` uniquement.
  - Avec ce cookie, seul le compteur de l'appareil s'applique (mêmes seuils), pas les verrous par IP et par identifiant : un attaquant qui verrouille un compte bloque les nouveaux navigateurs, pas celui du titulaire.
  - Il ne remplace ni le mot de passe ni la double authentification. Une rotation de la clé maître l'invalide.
- **Re-confirmations** d'un utilisateur connecté (changement de mot de passe, double authentification, codes de secours, administration des utilisateurs) : compteur propre à l'utilisateur, mêmes seuils, distinct des verrous de connexion.
  - Une session volée ne permet pas de deviner le mot de passe.
  - Des échecs de connexion provoqués par un tiers n'empêchent pas le titulaire de gérer son compte.
  - Un mot de passe correct ne remet pas ce compteur à zéro, pour ne pas relancer les essais du code qui suit.

### Adresse IP du client

- `X-Forwarded-For` n'est lu que si le proxy figure dans `TRUSTED_PROXIES`. La liste est lue de droite à gauche : la première adresse qui n'est pas un proxy de confiance est retenue, et ce que le client a écrit lui-même est ignoré.
- `X-Real-IP` n'est jamais lu.
- Par défaut (`auto`) : la boucle locale et les réseaux privés directement reliés à la machine (réseau Docker du proxy), pas tous les réseaux privés. Une autre machine du réseau local ne peut donc pas changer d'adresse à chaque essai.

### Double authentification

- TOTP (RFC 6238 : HMAC-SHA1, pas de 30 s, 6 chiffres, ±1 pas de tolérance), activable par chaque utilisateur dans *Paramètres › Sécurité*.
- Le code n'est demandé qu'après un mot de passe correct. Un code déjà accepté ne peut pas être rejoué, et les codes erronés comptent dans l'anti force brute.
- 10 codes de secours à usage unique (~50 bits chacun), stockés hachés (SHA-256).
- L'activation ferme les autres sessions ; la désactivation exige le mot de passe et un code.
- En cas de perte : `lightmail user reset-2fa <nom>` (ferme aussi toutes les sessions).

### Rôles

- Seuls les administrateurs accèdent à l'état du système (`/status`), aux métriques par session (`/metrics`), au logo et à la gestion des utilisateurs (`/users`). Un utilisateur classique reçoit `403`.
- Le dernier administrateur ne peut pas perdre son rôle.
- Créer, promouvoir, rétrograder ou supprimer un utilisateur redemande le mot de passe de l'administrateur (`confirmPassword`). Une session d'administrateur volée ne permet donc pas d'installer un second administrateur, qui survivrait au changement de mot de passe. Les refus sont journalisés (`administration refused: wrong password`).
- Pas d'inscription libre : le premier administrateur vient de `LIGHTMAIL_ADMIN_PASSWORD` ou de la ligne de commande.
- Toutes les routes `/api/v1` exigent une session, sauf `health`, `auth/login`, `auth/me`, `branding/logo` (lecture) et `openapi.yaml`. Chaque ressource est filtrée par utilisateur. Les deux points sont couverts par des tests automatiques.

## Comptes mail

- Changer l'hôte, le port ou le certificat CA d'un compte exige de **ressaisir son mot de passe**, testé sur le nouveau serveur : le mot de passe stocké n'est jamais envoyé à une nouvelle destination.
- Les serveurs et le certificat d'un compte OAuth2 ne sont pas modifiables (les jetons appartiennent au fournisseur).
- Passer de TLS à STARTTLS sur le même hôte et le même port reste libre.
- Chaque changement est journalisé avec l'IP (`account servers changed`).

## Connexions sortantes

- L'adresse IP réelle est filtrée **au moment de la connexion**, ce qui résiste au DNS rebinding.
  - Link-local et métadonnées cloud : toujours refusées.
  - Réseaux privés et boucle locale : réservés aux comptes des administrateurs par défaut (`BLOCK_PRIVATE_NETWORKS=admins`, ou `true` / `false`). Le statut est relu à chaque connexion.
- Les échecs avant identification du serveur mail (connexion, TLS, accueil) sont résumés à l'utilisateur, sans la réponse reçue ni les noms du certificat. Le détail va dans les journaux.
- Tests de connexion et découverte automatique : 10 d'affilée, puis 1 toutes les 30 s par utilisateur (`429 rate_limited`). Pas de balayage de ports ni de relais de force brute vers d'autres serveurs.
- Le serveur ne télécharge jamais d'URL issue d'un email.

## En-têtes HTTP

`Content-Security-Policy` stricte (`script-src 'self'`, `frame-ancestors 'none'`, `object-src 'none'`…), `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, `Cross-Origin-Opener-Policy` et `Cross-Origin-Resource-Policy: same-origin`, `Permissions-Policy` restrictive, `Strict-Transport-Security` en HTTPS, `Cache-Control: no-store` sur l'API.

## Secrets

| Secret | Stockage |
|---|---|
| Clé maître | Secret Docker (`secrets/master_key`, lecture seule), jamais en base ni dans les sauvegardes |
| Mots de passe IMAP/SMTP | `accounts.password_enc` : AES-256-GCM, contexte `account:<id>:password` |
| Jetons OAuth2 | `accounts.oauth_access_enc` / `oauth_refresh_enc` : AES-256-GCM, contextes distincts |
| `code_verifier` PKCE | `oauth_states.verifier_enc` : chiffré, à usage unique, 10 min |
| Secrets clients OAuth2 | Variables d'environnement ou fichiers `*_FILE` |
| Mot de passe de l'interface | Hachage Argon2id |
| Secret TOTP | `users.totp_secret_enc` : AES-256-GCM, contexte `user:<id>:totp` |
| Codes de secours | Hachages SHA-256 dans `users.totp_recovery` |

- Format chiffré : `v1.<id de clé>.<base64url(nonce‖chiffré)>`.
- Le **contexte** (table, ligne, champ) est authentifié : une valeur copiée vers un autre compte ou un autre champ ne se déchiffre pas.
- Au démarrage, un marqueur chiffré vérifie que la clé correspond à la base ; sinon le démarrage est refusé.

**Journaux** : les attributs au nom sensible (`password`, `token`, `secret`, `code`, `cookie`…) sont remplacés par `[REDACTED]`. Les motifs `Bearer …`, `access_token=…` et similaires sont masqués dans les erreurs. Les URL sont journalisées sans leur chaîne de requête, donc sans code OAuth. Un test vérifie, sur un parcours complet, l'absence du mot de passe IMAP, du mot de passe admin, du jeton CSRF et du cookie de session.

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

- `rotate-key` rechiffre tous les secrets dans une seule transaction, et refuse de tourner si le serveur est démarré.
- Les sauvegardes antérieures restent liées à l'**ancienne** clé : gardez-la tant que vous gardez ces sauvegardes.

## Recommandations

- Servez LightMail uniquement en HTTPS. Le port 8080 n'est publié que sur `127.0.0.1` : `LIGHTMAIL_BIND_ADDRESS=0.0.0.0` contourne le pare-feu de l'hôte, à réserver à un proxy distant avec filtrage du port.
- Gardez `LIGHTMAIL_BLOCK_PRIVATE_NETWORKS=admins`. Passez à `true` si aucun serveur mail local n'est nécessaire, et n'utilisez `false` que si tous les utilisateurs sont de confiance.
- Mettez l'image à jour régulièrement ([Mises à jour](UPGRADE.md)).
- Ne commitez jamais `.env` ni `secrets/` (déjà dans `.gitignore`).
- Chiffrez les sauvegardes hors site : elles contiennent les métadonnées et les corps en cache.

## Limites connues

- Le cache (en-têtes, corps téléchargés, pièces jointes) est stocké **en clair** dans le volume, comme dans un client lourd. Chiffrez le disque ou le volume si nécessaire.
- Les feuilles de style des emails restent actives dans l'iframe isolée, sans effet hors de celle-ci.
