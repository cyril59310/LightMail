# Sauvegardes et restauration

**Français** · [English](en/BACKUP.md)

Sauvegarder LightMail, vérifier une archive, restaurer, et migrer vers un autre serveur.

## Ce qui est sauvegardé

| Élément | Inclus | Remarque |
|---|---|---|
| Base SQLite : utilisateurs, comptes, réglages, dossiers, en-têtes, corps en cache, brouillons, file d'envoi | Oui | Instantané cohérent (`VACUUM INTO`), pris à chaud |
| Pièces jointes des brouillons et des envois en attente | Oui | Nécessaires à la reprise |
| Cache des pièces jointes reçues | Avec `-with-cache` | Re-téléchargeable depuis les serveurs |
| **Clé maître** | **Non, volontairement** | Sans elle, les mots de passe et jetons de l'archive sont inutilisables |

Vos emails restent chez vos fournisseurs. La sauvegarde évite de reconfigurer les comptes et de tout retélécharger.

L'archive est un `tar.gz` qui contient `manifest.json` (version, schéma, identifiant de clé, SHA-256 de chaque fichier), `lightmail.db` et `blobs/…`.

## Créer une sauvegarde

```bash
docker compose exec lightmail lightmail backup                  # → /data/backups/lightmail-AAAAMMJJ-HHMMSS.tar.gz
docker compose exec lightmail lightmail backup -out /data/backups/manuelle.tar.gz -with-cache
docker compose cp lightmail:/data/backups/manuelle.tar.gz ./    # copie hors du conteneur
```

L'archive contient des données personnelles : **chiffrez-la** avant de l'envoyer hors du serveur (restic, borg, rclone avec chiffrement…).

### Sauvegarde quotidienne (cron sur l'hôte)

```cron
0 3 * * *  cd /opt/lightmail && docker compose exec -T lightmail lightmail backup >/dev/null
30 3 * * * find /var/lib/docker/volumes/lightmail_lightmail-data/_data/backups -name '*.tar.gz' -mtime +14 -delete
```

L'image n'a pas de shell : la purge se fait depuis l'hôte, sur le volume. Vérifiez son chemin avec `docker volume inspect lightmail_lightmail-data`. Avec un dossier de l'hôte monté sur `/data`, utilisez `<dossier>/backups`.

## Vérifier une sauvegarde

```bash
docker compose exec lightmail lightmail verify-backup /data/backups/manuelle.tar.gz
```

La vérification contrôle :

- le SHA-256 de chaque fichier, et l'absence de fichier inattendu ;
- les noms d'entrée (`../`, chemins absolus et fichiers spéciaux refusés) ;
- l'intégrité de la base (`PRAGMA integrity_check`) ;
- que la clé configurée déchiffre bien les secrets (`keyMatches`).

Le code de sortie est non nul en cas de problème : la commande peut servir à une supervision.

## Restaurer

```bash
docker compose stop lightmail
docker compose run --rm --no-deps lightmail restore /data/backups/manuelle.tar.gz
docker compose start lightmail
```

`restore` :

1. refuse de tourner si le serveur est démarré (verrou du répertoire de données) ;
2. vérifie toute l'archive avant de modifier quoi que ce soit ;
3. refuse une archive dont le schéma est plus récent que la version installée ;
4. met la base actuelle de côté dans `/data/pre-restore-<date>/` ;
5. installe la base et les fichiers.

Au redémarrage, LightMail resynchronise ce qui a changé depuis.

## Migrer vers un autre serveur

1. **Ancien serveur** : créez une sauvegarde, puis copiez l'archive, `.env` et `secrets/master_key` (par un canal sûr).
2. **Nouveau serveur** : installez Docker, récupérez `docker-compose.yml` ([Installation](INSTALL.md#1-récupérer-les-fichiers)), replacez `.env` et `secrets/master_key` avec la même `LIGHTMAIL_VERSION`, puis `docker compose pull`.
3. Copiez l'archive dans le volume : `docker compose up -d && docker compose cp manuelle.tar.gz lightmail:/data/backups/`.
4. Restaurez-la (voir ci-dessus).
5. Mettez à jour le DNS. Si le domaine change, modifiez `LIGHTMAIL_PUBLIC_URL` **et** les URI de redirection des applications OAuth2.

## Procédure vérifiée

Le cycle complet a été exécuté sur le déploiement de référence : sauvegarde à chaud, modification, restauration, valeur d'origine retrouvée. Une mauvaise clé est détectée (`keyMatches: false`) et refusée au démarrage. Détails dans [Tests et mesures](TESTING.md#déploiement).
