# Contract: API mesh en lecture seule (ajouts de la 027)

Mêmes règles qu'en 025 :
- authentification requise, réponses JSON, masquage selon l'option de `serve` ;
- lecture de la base uniquement, sans aucune session avec le nœud ;
- aucune écriture (FR-016) : ni confiance, ni activation des réponses, ni envoi (#86) ;
- documentées dans `/openapi.json`.

## `GET /mesh` (champs ajoutés)

```json
{"enabled": true, "since": "…", "until": "…",
 "replies": {"enabled": false, "cause": "stop", "at": "2027-01-03T07:42:00Z",
             "window": "24h", "rate": 10, "daily": 20, "last_hour": 3, "last_day": 7},
 "link": "permanent",
 "trusted": 2,
 "node": {"…": "…"}, "queue": {"…": "…", "acks_pending": 0}, "rights": 3}
```

- `replies.cause` : `manual`, `deadline`, `daily`, `stop` ou `null`.
- **Pas de contact** pour la cause `stop` : le nom n'est affiché que par `bsms mesh status`.
  Cela reste cohérent avec le journal, mais un client API peut retrouver le SMS `mesh:stop` dans
  `/events?name=mesh_replies_off` (`inbox_id`), puis dans `/inbox/{id}`.
- `link` : `permanent` quand `serve` tient la connexion, sinon `on_demand`.

## `GET /mesh/trusted`

```json
{"trusted": [
  {"node": "!0000000b", "name": "Poche", "public_key": "<base64 44>", "key_prefix": "q3Zk7x",
   "key_changed": false, "created_at": "…", "last_seen": "…"}]}
```

La clé publique n'est pas un secret : elle est exposée en entier pour la comparer avec l'appli.

## `GET /mesh/replies?result=&limit=`

Messages directs reçus des nœuds de confiance (`mesh_rx`), **sans texte** :

```json
{"replies": [
  {"id": 31, "node": "!0000000b", "packet_id": 2882400018, "pki": true, "reply_id": 2882400001,
   "received_at": "…", "result": "queued", "cause": null, "batch": 11, "inbox_id": 40,
   "sms_id": 412, "sms_state": "sent", "ack": "done"}]}
```

- `result` : `queued` ou `refused`.
- `limit` : 50 par défaut, 500 au plus.
- Le destinataire et son numéro se lisent par `GET /messages/{sms_id}`, selon les règles de
  masquage existantes.

## `GET /messages` et `GET /messages/{id}`

Champ ajouté : `"mesh_rx_id": 31`, ou `null`. Il indique l'origine mesh (FR-008).

## `GET /mesh/messages`

Champs ajoutés : `dest` (`!%08x` ou `null`), `reply_to`, `emoji` (bool). `origin` peut valoir
`ack`. Toujours sans le texte.

## `GET /events?name=mesh_*`

Inclut les nouveaux événements (data-model.md), avec le champ `node`.
