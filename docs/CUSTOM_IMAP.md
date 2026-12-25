# Comptes IMAP/SMTP

**Français** · [English](en/CUSTOM_IMAP.md)

Ajouter un compte avec un identifiant et un mot de passe, pour les fournisseurs sans OAuth2 intégré. Les connexions IMAP et SMTP sont **testées avant l'enregistrement**, et le mot de passe est chiffré (AES-256-GCM) dès réception.

## Sécurité de la connexion

- Seuls **TLS** (IMAPS 993, SMTPS 465) et **STARTTLS obligatoire** (IMAP 143, Submission 587) sont acceptés. Pas de connexion en clair : un serveur qui n'annonce pas STARTTLS est refusé.
- Le certificat et le nom d'hôte sont **toujours vérifiés** (TLS 1.2 minimum).
- Certificat auto-signé (Proton Bridge, serveur interne) : collez-le, ou celui de son autorité, dans *Certificat CA supplémentaire*. La vérification reste active.
- Changer ensuite l'hôte, le port ou ce certificat demande de ressaisir le mot de passe du compte.

## Fournisseurs préconfigurés

| Fournisseur | IMAP | SMTP | Mot de passe |
|---|---|---|---|
| Gmail / Workspace | imap.gmail.com:993 TLS | smtp.gmail.com:465 TLS | OAuth2 recommandé, sinon mot de passe d'application (validation en 2 étapes requise) |
| Outlook / Microsoft 365 | outlook.office365.com:993 TLS | smtp.office365.com:587 STARTTLS | **OAuth2 uniquement** (Microsoft a supprimé l'authentification basique) |
| Yahoo Mail | imap.mail.yahoo.com:993 TLS | smtp.mail.yahoo.com:465 TLS | Mot de passe d'application |
| iCloud Mail | imap.mail.me.com:993 TLS | smtp.mail.me.com:587 STARTTLS | Mot de passe pour app (appleid.apple.com), identifiant = adresse iCloud |
| Zoho Mail | imap.zoho.com:993 TLS | smtp.zoho.com:465 TLS | Mot de passe d'application si la 2FA est active. IMAP à activer. Comptes UE : `imap.zoho.eu` / `smtp.zoho.eu` |
| Fastmail | imap.fastmail.com:993 TLS | smtp.fastmail.com:465 TLS | Mot de passe d'application obligatoire |
| Orange | imap.orange.fr:993 TLS | smtp.orange.fr:465 TLS | Mot de passe du compte |
| Free | imap.free.fr:993 TLS | smtp.free.fr:465 TLS | Mot de passe du compte (IMAP à activer chez Free) |
| La Poste | imap.laposte.net:993 TLS | smtp.laposte.net:465 TLS | Mot de passe du compte |
| Proton Mail | via Bridge | via Bridge | Mot de passe généré par Bridge ([voir plus bas](#proton-mail-via-bridge)) |

Ces réglages restent modifiables dans *Paramètres avancés*. En cas d'échec, vérifiez-les dans la documentation du fournisseur : ils peuvent changer.

**Pas d'OAuth2 pour Yahoo, iCloud, Fastmail et Zoho.** iCloud n'en propose pas pour IMAP ; Yahoo et Fastmail le réservent à des partenaires approuvés ; Zoho le propose, mais l'intégration n'est pas encore faite. Il suffirait d'une entrée dans `backend/internal/providers/providers.go` et d'identifiants client.

## Serveur personnalisé

Choisissez **Autre (IMAP / SMTP)**. LightMail cherche la configuration du domaine (autoconfig) et propose sinon `imap.<domaine>` et `smtp.<domaine>`. Renseignez le nom d'utilisateur s'il diffère de l'adresse.

Combinaisons usuelles : IMAP 993/TLS ou 143/STARTTLS ; SMTP 465/TLS ou 587/STARTTLS.

## Proton Mail (via Bridge)

Proton n'expose pas d'IMAP public. La voie officielle est **Proton Mail Bridge** (offres payantes), qui fournit un IMAP/SMTP local en STARTTLS avec un certificat auto-signé.

1. Faites tourner Bridge sur une machine joignable par le conteneur : le même hôte, ou un conteneur du même réseau Docker. Par défaut, il écoute sur `127.0.0.1:1143` (IMAP) et `127.0.0.1:1025` (SMTP).
2. Dans un conteneur, `127.0.0.1` désigne le conteneur lui-même : utilisez le nom du service Bridge ou l'adresse de l'hôte.
3. Dans Bridge, copiez le mot de passe IMAP/SMTP généré et **exportez le certificat TLS**.
4. Dans LightMail, choisissez *Proton Mail (via Bridge)*, indiquez l'hôte, les ports et le mot de passe Bridge, puis collez le certificat dans *Certificat CA supplémentaire*.
5. Bridge est sur un réseau privé : avec `LIGHTMAIL_BLOCK_PRIVATE_NETWORKS=admins` (par défaut), seul un compte ajouté par un **administrateur** peut le joindre. Pour tous les utilisateurs, passez la variable à `false`.

## Erreurs courantes

| Message | Cause probable |
|---|---|
| `IMAP authentication failed` | Mot de passe incorrect, mot de passe d'application requis, ou IMAP désactivé chez le fournisseur |
| `the server TLS certificate is not trusted` | Mauvais nom d'hôte, certificat auto-signé (ajoutez la CA) ou interception réseau |
| `connection refused by the server (wrong port?)` | Port ou mode de sécurité incorrect (993/TLS et 143/STARTTLS ne sont pas interchangeables) |
| `secure connection (TLS) failed` | Mauvais mode pour ce port (993/465 : TLS ; 143/587 : STARTTLS), ou serveur sans STARTTLS |
| `the server did not answer as an IMAP server` (ou `SMTP`) | Ce port n'est pas un serveur mail (mauvais port ou mauvais hôte) |
| `connection to this address is blocked by the server policy` | Adresse privée refusée par `LIGHTMAIL_BLOCK_PRIVATE_NETWORKS` (`true`, ou `admins` pour un non-administrateur), ou adresse link-local / métadonnées cloud (toujours refusées) |
| `too many connection tests` | Plus de 10 tests rapprochés : un nouveau test est possible toutes les 30 s |
| SMTP `535 5.7.139` (Microsoft) | SMTP AUTH désactivé pour la boîte ou le locataire |

Avant que le serveur soit identifié comme serveur mail, l'interface n'affiche qu'un message générique. Le détail technique, qui pourrait révéler ce qui tourne à cette adresse, n'est écrit que dans les journaux (`connection test failed`, `sync failed`).

**Après une erreur d'authentification**, LightMail suspend les tentatives automatiques, pour éviter un verrouillage chez le fournisseur, jusqu'à la correction du mot de passe ou un clic sur *Reconnecter*. Les erreurs réseau sont réessayées avec un délai croissant, de 30 s à 15 min.
