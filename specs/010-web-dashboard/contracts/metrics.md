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

## Mesures

| Nom | Type | Unité | Attributs | Signification |
|-----|------|-------|-----------|---------------|
| `bsms.sms.finished` | counter | `{sms}` | queue, state, priority | SMS terminés (états `sent`, `rejected`, `unknown`, `expired`), datés de leur fin |
| `bsms.sms.queued` | gauge | `{sms}` | queue, state, priority | SMS actifs maintenant (`pending`, `sending`) |
| `bsms.sms.dlq` | gauge | `{sms}` | queue, state | SMS en DLQ maintenant (`rejected`, `unknown`, `expired`) |
| `bsms.sender.retry_in` | gauge | `s` | queue | délai avant le prochain essai de connexion, 0 sinon |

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
