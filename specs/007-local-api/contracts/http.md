# Contrat HTTP : `bsms serve`

Base : `http://127.0.0.1:8080` (ou `[::1]`, `localhost`). JSON UTF-8. Auth Basic sauf mention.

| Méthode | Chemin | Auth | Succès | Erreurs |
|---------|--------|------|--------|---------|
| POST | `/messages`, `/message` | oui | 202 message | 400, 401, 409, 413, 415, 421, 500 |
| GET | `/messages` | oui | 200 liste | 400, 401 |
| GET | `/messages/{id}`, `/message/{id}` | oui | 200 message | 401, 404 |
| DELETE | `/messages/{id}` | oui | 200 message | 401, 404 |
| GET | `/health` | non | 200 / 503 | — |
| GET | `/openapi.json` | non | 200 OpenAPI 3.1 | — |
| GET | `/docs/` | non | 200 Swagger UI | — |

## POST /messages

```json
{
  "id": "rdv-2026-12-31",
  "textMessage": {"text": "Bonjour"},
  "phoneNumbers": ["+687000001", "michele", "famille"],
  "priority": 0,
  "ttl": 3600
}
```

Réponse 202 :

```json
{
  "id": "rdv-2026-12-31",
  "deviceId": "",
  "state": "Pending",
  "isHashed": false,
  "isEncrypted": false,
  "recipients": [{"phoneNumber": "+687000001", "state": "Pending"}],
  "states": {},
  "bsms": {"sms": [{"id": 42, "phoneNumber": "+687000001", "state": "pending", "alias": null, "group": null}]}
}
```

- `priority` : entier (≥100 urgent, 1–99 high, ≤0 low) ou `"low"|"high"|"urgent"`.
- `ttl` (s) ou `validUntil` (RFC 3339), exclusifs ; défaut 24 h.
- Ignorés : `withDeliveryReport`, `simNumber`, `deviceId`, `?skipPhoneValidation`,
  `?deviceActiveWithin`. Refusés : `dataMessage`, `mmsMessage`, `isEncrypted: true`, `scheduleAt`.
- Destinataire invalide, ambigu ou introuvable → 400, rien en file,
  `data.phoneNumber` = valeur fautive, message de `send` (suggestions comprises).

## GET /messages

`?state=Pending|Processed|Failed|Cancelled`, `?limit=1..100` (50), `?offset=0`. Plus récents
d'abord. Liste de messages (même forme que ci-dessus).

## DELETE /messages/{id}

Annule les SMS encore en attente du message (comme `queue cancel`) ; renvoie l'état.

## États

Voir [research.md R8](../research.md#r8--correspondance-des-états). `Processed` = accepté par le
téléphone, ou résultat inconnu avec `error` « … ne pas renvoyer ».

## Erreurs

```json
{"code": 400, "message": "destinataire introuvable : michel (proche : michele)", "data": {"phoneNumber": "michel"}}
```

401 porte `WWW-Authenticate: Basic realm="bsms"`.

## GET /health

```json
{"status": "pass", "version": "0.7.0",
 "checks": {"queue:pending": {"status": "pass", "observedValue": 0},
            "poll": {"status": "pass", "description": "envoi actif"}}}
```

`poll` en `warn` avec `serve --no-poll` (« envoi désactivé : les messages restent en file »).
503 + `fail` si la base est illisible.
