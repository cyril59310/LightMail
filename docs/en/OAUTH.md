# OAuth2: Google and Microsoft

[Français](../OAUTH.md) · **English**

Connect Gmail and Outlook / Microsoft 365 without giving LightMail the account password.

## How it works

- **Authorization Code flow with PKCE (S256)**: the user signs in on the provider's own page.
- LightMail receives an access token (≈ 1 h) and a refresh token, encrypted at rest, and uses them with **XOAUTH2** for IMAP and SMTP.
- You create **your own OAuth application** with each provider: none is shipped, and none must be committed.

Redirect URIs to register, exactly (derived from `LIGHTMAIL_PUBLIC_URL`, never from the `Host` header):

| Provider | Redirect URI |
|---|---|
| Google | `https://mail.example.com/api/v1/oauth/google/callback` |
| Microsoft | `https://mail.example.com/api/v1/oauth/microsoft/callback` |

## Legal pages

Google and Microsoft ask for the URL of a home page, a privacy policy and terms of service. LightMail serves them itself, publicly, in French and English:

| Page | URL to register |
|---|---|
| Home page | `https://mail.example.com/about` |
| Privacy policy | `https://mail.example.com/privacy` |
| Terms of service | `https://mail.example.com/terms` |

- The language follows the browser (English by default, which is what review teams see); `?lang=fr` or `?lang=en` forces it.
- The policy includes the *Limited Use* disclosure Google requires for the `https://mail.google.com/` scope, the requested scopes, data retention and GDPR rights.
- Register the domain of `LIGHTMAIL_PUBLIC_URL` (or its parent) as an **authorised domain** at Google, and verify it in Search Console.

Fill in the operator before submitting the application, otherwise the pages show "the administrator of this instance" with no contact:

```ini
LIGHTMAIL_LEGAL_OPERATOR=First Last        # or your organisation
LIGHTMAIL_LEGAL_CONTACT=privacy@example.com
LIGHTMAIL_LEGAL_JURISDICTION=France
```

If you edit the templates (`backend/internal/legal/templates/`), update the `legal.Updated` date too.

---

## Google (Gmail, Google Workspace)

### 1. Project and consent screen

1. In the [Google Cloud Console](https://console.cloud.google.com/), create a project.
2. **Google Auth Platform**:
   - *User type*: **Internal** if you only use accounts of your Workspace organisation (no Google review). Otherwise **External**.
   - Application name, support email, authorised domain.
3. **Data access**: add the scopes `https://mail.google.com/` (the only one that opens IMAP/SMTP, classed as "restricted"), `openid` and `.../auth/userinfo.email`.
4. **Audience**: in *Testing* mode, add your addresses as test users.

### 2. Client ID

*Credentials › Create credentials › OAuth client ID*, type **Web application**, with the redirect URI above. Locally, `http://localhost:8080/api/v1/oauth/google/callback` is accepted.

```ini
LIGHTMAIL_GOOGLE_CLIENT_ID=123456789-xxxx.apps.googleusercontent.com
LIGHTMAIL_GOOGLE_CLIENT_SECRET=GOCSPX-...
# or: LIGHTMAIL_GOOGLE_CLIENT_SECRET_FILE=/run/secrets/google_client_secret
```

Then `docker compose up -d`.

### 3. Good to know

- **Testing mode**: refresh tokens expire **after 7 days**, then you must click *Reconnect*. For lasting use, publish the application or switch to the *Internal* type.
- **Published but unverified application**: Google shows a warning (*Advanced › Go to…*) and caps the number of users. Fine for personal or family use; public distribution requires Google's verification, including a security assessment.
- **Google Workspace**: the administrator can block third-party apps (*Security › Access and data control › API controls*). Mark the client ID as trusted then, and check that IMAP is allowed.
- **Revocation**: *Revoke authorisation* (*Settings › Accounts*) revokes the token at Google, then deletes it. Access can also be removed at <https://myaccount.google.com/permissions>.
- **Without OAuth2**: an app password works too (*Use an app password instead* button).

---

## Microsoft (Outlook.com, Hotmail, Live, Microsoft 365)

### 1. Register the application

1. [Microsoft Entra admin center](https://entra.microsoft.com/) › *Applications › App registrations › New registration*.
2. *Supported account types*:
   - personal **and** work accounts → `LIGHTMAIL_MICROSOFT_TENANT=common`;
   - your organisation only (*Single tenant*) → `LIGHTMAIL_MICROSOFT_TENANT=<tenant ID>`.
3. *Redirect URI*: **Web** platform, with the URI above.

### 2. Client secret

*Certificates & secrets › New client secret*. Copy the **Value**, not the "Secret ID".

The secret expires (24 months at most): note the date and renew it in time, otherwise accounts fall into "Reconnection required".

### 3. Permissions

*API permissions › Microsoft Graph › Delegated permissions*: `IMAP.AccessAsUser.All`, `SMTP.Send`, `offline_access`, `openid`, `email`, `profile`. Depending on the tenant, an administrator must **grant admin consent**.

```ini
LIGHTMAIL_MICROSOFT_CLIENT_ID=00000000-0000-0000-0000-000000000000
LIGHTMAIL_MICROSOFT_CLIENT_SECRET=...
LIGHTMAIL_MICROSOFT_TENANT=common
```

LightMail requests the `https://outlook.office.com/IMAP.AccessAsUser.All` and `https://outlook.office.com/SMTP.Send` scopes, as Microsoft requires for IMAP/SMTP.

### 4. Good to know

LightMail tests IMAP **and** SMTP right after authorisation, and shows the exact error.

- **IMAP disabled**: the account is not created. The administrator enables it with `Set-CASMailbox -Identity user@domain -ImapEnabled $true`.
- **SMTP AUTH disabled** (common): the account is created for receiving, with a warning. Enable it with `Set-CASMailbox -Identity user@domain -SmtpClientAuthenticationDisabled $false`.
- **Conditional access / MFA**: handled by Microsoft's sign-in page. If a policy blocks the application, Microsoft's error is shown.
- **Personal accounts**: sending goes through `smtp-mail.outlook.com:587`, work accounts through `smtp.office365.com:587` (picked automatically from the token).
- **Revocation**: Microsoft has no revocation for this kind of application, so LightMail deletes the local tokens. Access is removed at <https://account.live.com/consent/Manage> (personal) or <https://myapps.microsoft.com> (work).
- Microsoft rotates refresh tokens: every new one is saved.

---

## Token lifecycle

| Event | Behaviour |
|---|---|
| Access token expired, or less than 2 min from expiry | Automatic refresh, one at a time per account |
| Token refused by IMAP/SMTP | One refresh, then a single retry |
| `invalid_grant` (revocation, password change, 7 days in Testing mode…) | Tokens deleted, account in "Reconnection required", notification, synchronisation stopped |
| *Reconnect* | New flow with `login_hint`. The mailbox must be the same one, otherwise `account_mismatch` |
| Account deleted | Revocation (Google), then tokens deleted |

## Flow security

- Random 256-bit `state`, **single use**, valid for 10 min, stored hashed and bound to the session that started the flow (against login CSRF).
- The PKCE `code_verifier` is encrypted on the server, never exposed to the browser.
- The ID token comes straight from the provider over verified TLS. `iss`, `aud`, `exp`, `email_verified` (Google) and `tid` (Microsoft) are checked.
- Codes, tokens and secrets never appear in logs. The result is passed to the interface in the URL fragment (`#`), which is not sent to the server.
