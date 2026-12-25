# Limitations connues

**Français** · [English](en/LIMITATIONS.md)

Ce que LightMail 1.0 ne fait pas, et les comportements à connaître.

## Non disponible

- **PostgreSQL** : SQLite uniquement. L'accès aux données passe par `internal/store`, mais les requêtes (FTS5, `INDEXED BY`, `json_each`) sont propres à SQLite. `LIGHTMAIL_DATABASE_URL=postgres://…` est refusé au démarrage.
- **OAuth2 pour Yahoo, Zoho, Fastmail, iCloud** : mot de passe d'application uniquement ([raisons](CUSTOM_IMAP.md#fournisseurs-préconfigurés)).
- **Inscription libre et réinitialisation de mot de passe par email** : les comptes sont créés par un administrateur.
- **Clés de sécurité (WebAuthn)** : la double authentification se fait par TOTP.
- **Filtres et règles de classement**.
- **Vue en conversations dans la liste** : les fils sont détectés (Message-ID, In-Reply-To, References) et affichés dans le lecteur, mais la liste reste par message.
- **Contacts et calendriers synchronisés** (CardDAV/CalDAV) : le carnet d'adresses est local, propre à chaque utilisateur, sans import ni export vCard.
- **Mode hors ligne, PWA, Web Push** : les notifications navigateur ne fonctionnent qu'onglet ouvert.
- **S/MIME, PGP**.
- **Import/export de configuration** : seul l'export d'un message au format EML existe.
- **Envoi automatique d'accusés de lecture** : LightMail peut en *demander* (`Disposition-Notification-To`), mais n'en envoie pas, par choix de confidentialité.

## Comportements à connaître

**Gmail**
- Chaque libellé est un dossier IMAP : un message à plusieurs libellés apparaît dans chacun, et peut apparaître en double dans *Favoris*.
- « Tous les messages », « Suivis » et « Importants » ne sont pas synchronisés par défaut, pour éviter les doublons (réactivables par dossier).
- *Archiver* déplace vers « Tous les messages », ce qui retire le libellé Boîte de réception.
- Les étiquettes LightMail sont distinctes des libellés Gmail.

**Synchronisation**
- **QRESYNC** n'est pas utilisé (absent de go-imap v2) : les suppressions faites ailleurs sont détectées en comparant les UID quand le nombre de messages ne correspond pas.
- **Sans CONDSTORE**, les changements de drapeaux faits ailleurs arrivent au plus tard après `SYNC_FLAG_REFRESH` (10 min), ou tout de suite pour l'INBOX via IDLE.
- **Sans UIDPLUS**, la suppression définitive purge aussi les autres messages marqués `\Deleted` du dossier (comportement IMAP standard, comme Thunderbird).

**Étiquettes**
- Une étiquette est un mot-clé IMAP posé sur le message, sur le serveur. Le mot-clé vient du nom à la création (`Travail` → `travail`, comme Thunderbird) et ne change plus : renommer une étiquette ne touche pas aux messages.
- Sur un serveur qui refuse les mots-clés (Outlook, certains Exchange), l'étiquette est enregistrée dans LightMail seulement.

**Recherche**
- La recherche locale couvre les en-têtes, les extraits et le corps des messages **déjà ouverts**.
- *Rechercher sur le serveur* (IMAP SEARCH) couvre tout le contenu, un dossier à la fois. `has:attachment` n'existe pas en IMAP et s'applique localement aux résultats.

**Rédaction et envoi**
- La copie d'un brouillon sur le serveur ne contient pas les destinataires Cci (gardés dans le brouillon local).
- Pour les fournisseurs inconnus, LightMail vérifie par Message-ID qu'une copie n'est pas déjà dans « Envoyés » avant d'en ajouter une. L'option *Le serveur enregistre lui-même les messages envoyés* désactive cette copie.
- Annulation d'envoi : 30 s au maximum.

**Déploiement**
- Les corps et pièces jointes téléchargés sont stockés en clair dans le volume, et purgés après `CACHE_TTL` (30 jours) ou au-delà de `CACHE_MAX_MB`. Les en-têtes sont conservés.
- LightMail se sert à la racine d'un domaine ou sous-domaine (`https://mail.example.com`), pas sous un chemin (`https://example.com/mail`).
- Le verrou du répertoire de données n'est actif que sous Linux/Unix. Windows ne sert qu'au développement.

## Non vérifié en conditions réelles

Les connexions OAuth2 réelles, les fournisseurs du marché et le chemin CONDSTORE n'ont pas été testés faute d'identifiants ou de serveur adapté. Voir [Tests et mesures](TESTING.md#non-testé).
