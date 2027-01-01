# Contract: API mesh en lecture seule (`bsms serve`)

Mêmes règles que les routes existantes : authentification requise, JSON, masquage selon
l'option de `serve`. Aucune route n'ouvre de session avec le nœud : elles lisent la base.
Aucune écriture (#86). Documentées dans `/openapi.json`.

## `GET /mesh`

```json
{"enabled": true, "since": "2027-01-01T10:00:00Z", "until": "2027-01-04T10:00:00Z",
 "node": {"link": "tcp", "address": "127.0.0.1:4403", "local": true,
          "last_seen": "2027-01-01T10:05:00Z", "reachable": true},
 "queue": {"pending": 2, "unknown": 0, "expired_24h": 0, "sent_last_hour": 3, "rate": 20,
           "resume_at": null},
 "rights": 3}
```

`link` : `serial`, `tcp`, `simulated` (démo) ou `null` (non configuré) ; `last_seen` : dernière
lecture des canaux ; `reachable` : résultat de la dernière session (`null` si aucune). Pour
`serial`, `address` est le chemin du port. L'identifiant du nœud n'est pas conservé en base :
`bsms mesh status` l'affiche après sa session.

## `GET /mesh/channels`

```json
{"channels": [
  {"index": 0, "key": "pub", "name": "", "display": "LongFast", "role": "primary", "seen_at": "…"},
  {"index": 2, "key": "famille", "name": "famille", "display": "famille", "role": "secondary", "seen_at": "…"}]}
```

Jamais de clé de chiffrement.

## `GET /mesh/rights`

```json
{"rights": [
  {"kind": "group", "name": "famille", "channels": ["famille"]},
  {"kind": "contact", "name": "maman", "channels": [
     {"channel": "bsms-prive", "via": null},
     {"channel": "famille", "via": "famille"}]}],
 "unknown_channels": []}
```

`name` : alias du contact ou nom du groupe (pas de numéro).

## `GET /mesh/messages?state=&limit=`

```json
{"messages": [{"id": 12, "batch": 11, "part": 2, "parts": 3, "origin": "sms", "inbox_id": 40,
  "channel": "famille", "state": "pending", "bytes": 201, "created_at": "…", "deadline": "…",
  "attempts": 1, "sent_at": null, "cause": null}]}
```

Sans le texte. `limit` : 50 par défaut, 500 au plus. `state` : un des états de data-model.md.

## `GET /events?name=mesh_*`

Filtre par préfixe, comme la CLI.
