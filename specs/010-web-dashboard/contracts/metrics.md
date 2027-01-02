# Contrat : jeu de mesures de bsms

Source unique des chiffres du tableau de bord (FR-017) et des noms que publiera le futur
export OpenTelemetry. Noms et unités suivent les conventions OTel ; les attributs sont fermés
et ne portent jamais de numéro, d'alias, de nom, de texte ni d'identifiant client.

## Attributs

| Attribut | Valeurs |
|----------|---------|
| `bsms.queue` | nom de la file (`default`) |
| `bsms.sms.state` | `pending`, `sending`, `sent`, `rejected`, `unknown`, `expired` |
| `bsms.sms.priority` | `low`, `high`, `urgent` |
| `bsms.sender.phase` | `active`, `paused`, `waiting`, `unreachable`, `off` (028) |

## Mesures

| Nom | Type | Unité | Attributs | Signification |
|-----|------|-------|-----------|---------------|
| `bsms.sms.finished` | counter | `{sms}` | queue, state, priority | SMS terminés (états `sent`, `rejected`, `unknown`, `expired`), datés de leur fin |
| `bsms.sms.queued` | gauge | `{sms}` | queue, state, priority | SMS actifs maintenant (`pending`, `sending`) |
| `bsms.sms.dlq` | gauge | `{sms}` | queue, state | SMS en DLQ maintenant (`rejected`, `unknown`, `expired`) |
| `bsms.sender.retry_in` | gauge | `s` | queue | délai avant le prochain essai de connexion, 0 sinon |
| `bsms.sender.state` | gauge | `{state}` | queue, phase | 1 pour la phase actuelle de l'envoi, 0 pour les autres (028) |
| `bsms.phone.signal` | gauge | `{bar}` | — | signal mobile lu sur le téléphone, 0 à 5 ; absente tant qu'il n'est pas lu (028) |
| `bsms.phone.battery` | gauge | `%` | — | charge du téléphone ; absente tant qu'elle n'est pas lue (028) |
| `bsms.inbox.received` | counter | `{sms}` | — | SMS reçus enregistrés (#81) |
| `bsms.backup.last_timestamp` | gauge | `s` | — | date Unix de la dernière sauvegarde du dossier des sauvegardes, 0 sans sauvegarde |
| `bsms.backup.files` | gauge | `{file}` | — | sauvegardes de la base dans ce dossier |
| `bsms.backup.keep` | gauge | `{file}` | — | limite de la rotation (`backup.keep`), 0 = toutes |
| `bsms.backup.size` | gauge | `By` | — | taille totale de ces sauvegardes |
| `bsms.db.size` | gauge | `By` | — | taille de la base, WAL compris |

## Export Prometheus (`GET /metrics`, #81)

Nom Prometheus = nom OTel avec `.` → `_`, suffixe `_seconds` pour l'unité `s`, `_bytes` pour `By`, `_percent` pour `%`, `_total` pour
un compteur ; attributs → labels (`bsms_queue`, `bsms_sms_state`, `bsms_sms_priority`, `bsms_sender_phase`).
L'opérateur mobile n'est jamais publié.
Les compteurs viennent de la table `metric_total`, tenue par des triggers SQLite (fin d'un SMS,
réception) : monotones malgré les purges et les redémarrages. Toutes les combinaisons état ×
priorité de la file sont publiées, à 0 au besoin.

## Correspondance avec le tableau de bord

| Carte | Calcul |
|-------|--------|
| En attente | Σ `bsms.sms.queued{state=pending}` |
| Envoyés | Σ `bsms.sms.finished{state=sent}` sur la période |
| Rejetés | Σ `bsms.sms.finished{state=rejected}` sur la période |
| Inconnus | Σ `bsms.sms.finished{state=unknown}` sur la période |
| Expirés | Σ `bsms.sms.finished{state=expired}` sur la période |
| DLQ | Σ `bsms.sms.dlq` |

Histogramme : `bsms.sms.finished` par heure ou par jour ; « échecs » = `rejected` + `unknown`.

Le README reprend ce tableau (FR-019).
