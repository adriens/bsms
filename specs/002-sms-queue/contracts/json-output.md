# Contract: sortie `--json` (file d'attente)

Conventions de [001 json-output.md](../../001-send-sms-bluetooth/contracts/json-output.md) :
un unique objet JSON terminé par `\n` sur stdout, jamais d'ANSI, erreurs comprises
(`{"error","code"}`), avertissements et rappels supprimés. **Exception** : `queue poll --watch`
écrit un objet par ligne (JSON Lines). Instants en RFC 3339 avec fuseau local. Numéros fictifs.

## Objet SMS (réutilisé)

```json
{"id":12,"queue":"default","number":"+687000001","text":"Alerte porte","encoding":"gsm7","segments":1,
 "priority":"urgent","state":"pending","enqueued_at":"2026-12-31T09:30:00+11:00",
 "deadline":"2026-12-31T18:00:00+11:00","attempts":0,"last_error":null,"device":null,
 "finished_at":null,"replay_of":null,"replayed_as":null}
```

`state` : `pending` | `sending` | `sent` | `rejected` | `unknown` | `expired` | `cancelled`.

## send --queue

```json
{"queued":true,"sms":{…}}
```

## queue list / history / dlq

```json
{"queue":"default","sms":[{…},{…}]}
{"queue":"default","sms":[{…}],"totals":{"rejected":0,"unknown":1,"expired":1}}
```

`totals` uniquement pour `dlq` ; liste vide → `"sms":[]`.

## queue cancel / priority

```json
{"queue":"default","sms":{…}}
```

## queue replay

```json
{"queue":"default","replayed":11,"sms":{…}}
```

## queue poll (passe)

```json
{"queue":"default","device":"AA:BB:CC:DD:EE:FF","sent":2,"rejected":0,"unknown":0,"expired":1,"pending":0}
```

`device` vaut `null` si aucun téléphone n'a pu être choisi. Code de sortie selon
[cli.md](./cli.md).

## queue poll --watch (JSON Lines, une ligne par événement)

```json
{"time":"2026-12-31T09:30:00+11:00","event":"sent","id":12,"queue":"default","priority":"urgent","state":"sent"}
{"time":"2026-12-31T09:31:00+11:00","event":"connect_failed","id":13,"queue":"default","priority":"low","state":"pending","cause":"téléphone injoignable","retry_in":"4s"}
{"time":"2026-12-31T09:35:00+11:00","event":"stopped","queue":"default"}
```

`event` : `started` | `sent` | `rejected` | `unknown` | `expired` | `connect_failed` |
`phone_back` | `stopped`. Jamais de numéro ni de texte (constitution II). Champs absents quand
sans objet (`id` pour `started`/`stopped`/`phone_back`, `cause` hors échec).

## Erreurs

```json
{"error":"#12 n'est pas en attente (état : envoyé)","code":1}
{"error":"#7 n'est pas dans la DLQ (état : en attente)","code":1}
{"error":"--ttl n'a de sens qu'avec --queue","code":2}
```
