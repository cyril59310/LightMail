# OAuth2 : Google et Microsoft

**Français** · [English](en/OAUTH.md)

Connecter Gmail et Outlook / Microsoft 365 sans donner son mot de passe à LightMail.

## Principe

- Flux **Authorization Code avec PKCE (S256)** : l'utilisateur se connecte sur la page officielle du fournisseur.
- LightMail reçoit un jeton d'accès (≈ 1 h) et un jeton de renouvellement, chiffrés au repos, utilisés en **XOAUTH2** pour IMAP et SMTP.
- Vous créez **votre propre application OAuth** chez chaque fournisseur : aucun identifiant n'est fourni, et aucun ne doit être commité.

URI de redirection à déclarer, à l'identique (dérivées de `LIGHTMAIL_PUBLIC_URL`, jamais de l'en-tête `Host`) :

| Fournisseur | URI de redirection |
|---|---|
| Google | `https://mail.example.com/api/v1/oauth/google/callback` |
| Microsoft | `https://mail.example.com/api/v1/oauth/microsoft/callback` |

## Pages légales

Google et Microsoft demandent l'URL d'une page d'accueil, d'une politique de confidentialité et de conditions d'utilisation. LightMail les sert lui-même, publiquement, en français et en anglais :

| Page | URL à déclarer |
|---|---|
| Page d'accueil | `https://mail.example.com/about` |
| Politique de confidentialité | `https://mail.example.com/privacy` |
| Conditions d'utilisation | `https://mail.example.com/terms` |

- La langue suit le navigateur (anglais par défaut, ce que voient les équipes de vérification) ; `?lang=fr` ou `?lang=en` la force.
- La politique contient la déclaration *Limited Use* exigée par Google pour le scope `https://mail.google.com/`, les scopes demandés, la conservation des données et les droits RGPD.
- Déclarez le domaine de `LIGHTMAIL_PUBLIC_URL` (ou son parent) comme **domaine autorisé** chez Google, et vérifiez-le dans la Search Console.

Renseignez l'exploitant avant de soumettre l'application, sinon les pages affichent « l'administrateur de cette instance » sans contact :

```ini
LIGHTMAIL_LEGAL_OPERATOR=Prénom Nom        # ou votre organisation
LIGHTMAIL_LEGAL_CONTACT=privacy@example.com
LIGHTMAIL_LEGAL_JURISDICTION=France
```

Si vous modifiez les modèles (`backend/internal/legal/templates/`), mettez aussi à jour la date `legal.Updated`.

---

## Google (Gmail, Google Workspace)

### 1. Projet et écran de consentement

1. Dans la [Google Cloud Console](https://console.cloud.google.com/), créez un projet.
2. **Google Auth Platform** :
   - *Type d'utilisateur* : **Interne** si vous n'utilisez que des comptes de votre organisation Workspace (pas de vérification Google). Sinon **Externe**.
   - Nom de l'application, e-mail d'assistance, domaine autorisé.
3. **Accès aux données** : ajoutez les scopes `https://mail.google.com/` (le seul qui ouvre IMAP/SMTP, classé « restreint »), `openid` et `.../auth/userinfo.email`.
4. **Audience** : en mode *Test*, ajoutez vos adresses comme utilisateurs de test.

### 2. Identifiant client

*Identifiants › Créer des identifiants › ID client OAuth*, type **Application Web**, avec l'URI de redirection ci-dessus. En local, `http://localhost:8080/api/v1/oauth/google/callback` est accepté.

```ini
LIGHTMAIL_GOOGLE_CLIENT_ID=123456789-xxxx.apps.googleusercontent.com
LIGHTMAIL_GOOGLE_CLIENT_SECRET=GOCSPX-...
# ou : LIGHTMAIL_GOOGLE_CLIENT_SECRET_FILE=/run/secrets/google_client_secret
```

Puis `docker compose up -d`.

### 3. À savoir

- **Mode Test** : les jetons de renouvellement expirent **au bout de 7 jours**, il faut alors cliquer sur *Reconnecter*. Pour un usage durable, publiez l'application ou passez en type *Interne*.
- **Application publiée mais non vérifiée** : Google affiche un avertissement (*Paramètres avancés › Accéder*) et limite le nombre d'utilisateurs. Acceptable pour un usage personnel ou familial ; une diffusion publique exige la vérification Google, avec une évaluation de sécurité.
- **Google Workspace** : l'administrateur peut bloquer les applications tierces (*Sécurité › Accès et contrôle des données › Commandes des API*). Déclarez alors l'ID client comme application de confiance, et vérifiez qu'IMAP est autorisé.
- **Révocation** : *Révoquer l'autorisation* (*Paramètres › Comptes*) révoque le jeton chez Google puis l'efface. Accès aussi retirable sur <https://myaccount.google.com/permissions>.
- **Sans OAuth2** : un mot de passe d'application fonctionne aussi (bouton « Utiliser plutôt un mot de passe d'application »).

---

## Microsoft (Outlook.com, Hotmail, Live, Microsoft 365)

### 1. Inscrire l'application

1. [Centre d'administration Microsoft Entra](https://entra.microsoft.com/) › *Applications › Inscriptions d'applications › Nouvelle inscription*.
2. *Types de comptes pris en charge* :
   - comptes personnels **et** professionnels → `LIGHTMAIL_MICROSOFT_TENANT=common` ;
   - votre organisation seulement (*Locataire unique*) → `LIGHTMAIL_MICROSOFT_TENANT=<ID du locataire>`.
3. *URI de redirection* : plateforme **Web**, avec l'URI ci-dessus.

### 2. Secret client

*Certificats et secrets › Nouveau secret client*. Copiez la **Valeur**, pas l'« ID du secret ».

Le secret expire (24 mois maximum) : notez la date et renouvelez-le à temps, sinon les comptes passent en « Reconnexion nécessaire ».

### 3. Permissions

*Autorisations d'API › Microsoft Graph › Autorisations déléguées* : `IMAP.AccessAsUser.All`, `SMTP.Send`, `offline_access`, `openid`, `email`, `profile`. Selon le locataire, un administrateur doit **accorder le consentement**.

```ini
LIGHTMAIL_MICROSOFT_CLIENT_ID=00000000-0000-0000-0000-000000000000
LIGHTMAIL_MICROSOFT_CLIENT_SECRET=...
LIGHTMAIL_MICROSOFT_TENANT=common
```

LightMail demande les scopes `https://outlook.office.com/IMAP.AccessAsUser.All` et `https://outlook.office.com/SMTP.Send`, comme l'exige Microsoft pour IMAP/SMTP.

### 4. À savoir

LightMail teste IMAP **et** SMTP juste après l'autorisation, et affiche l'erreur exacte.

- **IMAP désactivé** : le compte n'est pas créé. Activation par l'administrateur : `Set-CASMailbox -Identity user@domaine -ImapEnabled $true`.
- **SMTP AUTH désactivé** (fréquent) : le compte est créé pour la réception, avec un avertissement. Activation : `Set-CASMailbox -Identity user@domaine -SmtpClientAuthenticationDisabled $false`.
- **Accès conditionnel / MFA** : géré par la page de connexion Microsoft. Si une politique bloque l'application, l'erreur de Microsoft est affichée.
- **Comptes personnels** : l'envoi passe par `smtp-mail.outlook.com:587`, les comptes professionnels par `smtp.office365.com:587` (choix automatique selon le jeton).
- **Révocation** : Microsoft n'offre pas de révocation pour ce type d'application, LightMail efface les jetons locaux. L'accès se retire sur <https://account.live.com/consent/Manage> (personnel) ou <https://myapps.microsoft.com> (professionnel).
- Microsoft fait tourner les jetons de renouvellement : chaque nouveau jeton est enregistré.

---

## Cycle de vie des jetons

| Événement | Comportement |
|---|---|
| Jeton d'accès expiré, ou à moins de 2 min de l'expiration | Renouvellement automatique, un seul à la fois par compte |
| Jeton refusé par IMAP/SMTP | Un renouvellement, puis une seule nouvelle tentative |
| `invalid_grant` (révocation, changement de mot de passe, 7 jours en mode Test…) | Jetons effacés, compte en « Reconnexion nécessaire », notification, synchronisation arrêtée |
| *Reconnecter* | Nouveau flux avec `login_hint`. La boîte doit être la même, sinon erreur `account_mismatch` |
| Suppression du compte | Révocation (Google), puis effacement des jetons |

## Sécurité du flux

- `state` aléatoire de 256 bits, **à usage unique**, valable 10 min, stocké haché et lié à la session qui a lancé le flux (contre la CSRF de connexion).
- Le `code_verifier` PKCE est chiffré côté serveur, jamais exposé au navigateur.
- Le jeton d'identité vient directement du fournisseur, en TLS vérifié. `iss`, `aud`, `exp`, `email_verified` (Google) et `tid` (Microsoft) sont contrôlés.
- Codes, jetons et secrets n'apparaissent jamais dans les journaux. Le résultat est transmis à l'interface dans le fragment d'URL (`#`), qui n'est pas envoyé au serveur.
