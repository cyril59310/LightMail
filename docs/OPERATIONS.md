# Exploitation et diagnostic

**Français** · [English](en/OPERATIONS.md)

Surveiller LightMail, lire ses journaux et résoudre les problèmes courants.

## Commandes utiles

| Besoin | Commande |
|---|---|
| État du conteneur | `docker compose ps` |
| Journaux (JSON) | `docker compose logs -f lightmail` |
| Journaux lisibles | `LIGHTMAIL_LOG_FORMAT=text` dans `.env`, puis `docker compose up -d` |
| Plus de détails | `LIGHTMAIL_LOG_LEVEL=debug` (aucun secret journalisé, même en debug) |
| Version | `docker compose exec lightmail lightmail version` |
| Santé HTTP | `curl -s http://127.0.0.1:8080/api/v1/health` |
| Consommation | `docker stats lightmail` |
| Métriques Prometheus | `curl -H "Authorization: Bearer $TOKEN" http://127.0.0.1:8080/api/v1/metrics` (jeton `LIGHTMAIL_METRICS_TOKEN`) |
| État détaillé (administrateurs) | *Paramètres › À propos*, ou `GET /api/v1/status` |
| Sauvegarde | `docker compose exec lightmail lightmail backup` ([Sauvegardes](BACKUP.md)) |
| Mot de passe admin oublié | `docker compose exec -T lightmail lightmail user set-password admin <<< 'nouveau-mot-de-passe'` |
| Version du schéma | `docker compose exec lightmail lightmail migrate` |

L'image n'a pas de shell (distroless), volontairement : `docker compose exec lightmail sh` ne fonctionne pas. Pour inspecter les données, montez le volume dans un conteneur temporaire :

```bash
docker run --rm -it -v lightmail_lightmail-data:/data:ro alpine sh
```

## Santé et redémarrage

- `HEALTHCHECK` Docker toutes les 30 s : `lightmail healthcheck` appelle `/api/v1/health`, qui vérifie l'accès à la base.
- `restart: unless-stopped` : redémarrage automatique après une panne ou un redémarrage de l'hôte.
- Journaux Docker en rotation : 3 fichiers de 10 Mo.

## Métriques

| Métrique | Description |
|---|---|
| `lightmail_process_resident_bytes` | Mémoire résidente (VmRSS) |
| `lightmail_go_heap_alloc_bytes`, `lightmail_go_sys_bytes` | Tas Go, mémoire réservée par le runtime |
| `lightmail_cpu_seconds_total` | Temps CPU consommé |
| `lightmail_goroutines` | Goroutines |
| `lightmail_http_requests_total{class}`, `lightmail_http_request_duration_seconds` | Requêtes et latences de l'API |
| `lightmail_sync_runs_total{result}`, `lightmail_sync_duration_seconds` | Synchronisations et durée |
| `lightmail_messages_synced_total` | En-têtes stockés |
| `lightmail_imap_errors_total`, `lightmail_smtp_errors_total`, `lightmail_smtp_sent_total` | Erreurs et envois |
| `lightmail_imap_connections`, `lightmail_imap_idle_connections` | Connexions IMAP ouvertes, dont IDLE |
| `lightmail_messages_cached`, `lightmail_bodies_cached`, `lightmail_blob_bytes`, `lightmail_database_bytes` | Volume du cache |

## Problèmes fréquents

| Symptôme | Solution |
|---|---|
| Redémarrage en boucle, `MASTER_KEY does not match this database` | Mauvaise clé montée : remettez la bonne `secrets/master_key`, ou ajoutez l'ancienne dans `LIGHTMAIL_MASTER_KEY_OLD` |
| `LIGHTMAIL_MASTER_KEY ... is required` | `secrets/master_key` absent : [générez la clé](INSTALL.md#3-générer-la-clé-de-chiffrement) |
| `LIGHTMAIL_MASTER_KEY_FILE: ... permission denied` | Clé illisible par le conteneur : `sudo chown 65532:65532 secrets/master_key && sudo chmod 600 secrets/master_key` |
| `open /data/.lock: permission denied` | Le dossier de données de l'hôte n'appartient pas à `65532` : `sudo chown -R 65532:65532 <dossier>` ([Installation](INSTALL.md#données-dans-un-dossier-de-lhôte)) |
| Connexion refusée, 403 `bad_origin` | `LIGHTMAIL_PUBLIC_URL` ne correspond pas à l'URL du navigateur (schéma, domaine, port) |
| Session perdue en HTTP | En HTTPS, le cookie est `Secure`. Pour un test en HTTP, `PUBLIC_URL` doit être en `http://` (ou `LIGHTMAIL_COOKIE_SECURE=false`) |
| Nouveaux messages lents | Le reverse proxy ne doit pas bufferiser `/api/v1/events`. Vérifiez aussi `lightmail_imap_idle_connections` |
| Compte en « Authentification requise » | Mot de passe changé ou jeton OAuth2 révoqué : *Paramètres › Comptes › Reconnecter* |
| `429 locked` à la connexion | Trop d'échecs : patientez (durée dans `Retry-After`) |
| OAuth : `redirect_uri_mismatch` | L'URI déclarée doit être exactement `LIGHTMAIL_PUBLIC_URL` + `/api/v1/oauth/<fournisseur>/callback` |
| Gmail redemande la connexion chaque semaine | Application OAuth en mode *Test* (jetons de 7 jours), voir [OAuth2](OAUTH.md) |
| Toutes les connexions ont l'IP du proxy | Le proxy manque à `LIGHTMAIL_TRUSTED_PROXIES` ([Installation](INSTALL.md#option-c--votre-reverse-proxy)) |

## Entretien automatique

Toutes les 10 minutes, LightMail :

- purge les sessions et états OAuth expirés, et les notifications de plus de 90 jours ;
- supprime les téléversements orphelins de plus de 7 jours ;
- purge les corps de messages plus anciens que `CACHE_TTL` ;
- vide le cache de pièces jointes au-delà de `CACHE_MAX_MB` ou de `CACHE_TTL` ;
- supprime les fichiers orphelins et lance `PRAGMA optimize`.
