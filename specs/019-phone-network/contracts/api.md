# Contract: API locale

## `GET /events`

Chaque événement peut porter `network` (NetworkState, data-model). Filtre `name` accepte les six
nouveaux noms.

```json
{"seq":2150,"time":"2027-01-01T16:00:00+11:00","event":"network_lost","source":"serve",
 "level":"warn","queue":"default",
 "network":{"service":false,"signal":0,"roaming":false,"battery":60,"at":"2027-01-01T16:00:00+11:00"}}
```

## `GET /health`

Partie ajoutée :

```json
"network": {"enabled": true, "last_read": "2027-01-01T16:00:00+11:00", "last_error": null,
            "state": {"service": true, "signal": 4, "roaming": false, "operator": "Démo Télécom",
                      "battery": 76, "at": "2027-01-01T16:00:00+11:00"}}
```

`last_error` : `reserved`, `refused`, `unreachable` ou null. `openapi.json` décrit les deux
ajouts.
