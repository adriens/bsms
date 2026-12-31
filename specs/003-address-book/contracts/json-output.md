# Contract: sortie `--json` (carnet d'adresses)

Conventions de [001](../../001-send-sms-bluetooth/contracts/json-output.md) et
[002](../../002-sms-queue/contracts/json-output.md) inchangées : un objet JSON par commande sur
stdout, sans ANSI, erreurs `{"error","code"}`. Numéros fictifs.

## Objets

```json
{"alias":"michele","name":"Michèle","number":"+687000001","note":null,"groups":["famille"],
 "created_at":"2027-01-10T09:00:00+11:00","updated_at":"2027-01-10T09:00:00+11:00"}
```

Contact. `groups` trié, `[]` si aucun.

```json
{"name":"famille","description":null,"members":["michele","paul"],
 "created_at":"2027-01-10T09:00:00+11:00","updated_at":"2027-01-10T09:00:00+11:00"}
```

Groupe. `members` trié par alias (`group list` : `"size":2` à la place de `members`).

## Objet SMS (002) — champs ajoutés

`"alias":"michele"` et `"group":"famille"` ; `null` quand sans objet. Les autres champs sont
inchangés (rétrocompatible).

## contact add / edit / show

```json
{"contact":{…},"warnings":["numéro local conservé tel quel : configure l'indicatif avec bsms config set country +687"]}
```

`warnings` absent si vide.

## contact list / group list

```json
{"contacts":[{…},{…}]}
{"groups":[{…}]}
```

## contact rm / group rm

```json
{"removed":"michele","groups":["famille"]}
{"removed":"famille","members":2}
```

## group create / add / remove / rename / show

```json
{"group":{…}}
```

## contact import

```json
{"dry_run":false,"added":2,"replaced":0,"skipped":1,
 "entries":[{"alias":"michele","number":"+687000001","action":"added"},
            {"alias":"paul","number":"+687000002","action":"added","note":"2 numéros : mobile retenu"},
            {"alias":"marie","action":"skipped","cause":"alias déjà utilisé (contact)"}]}
```

`action` : `added` | `replaced` | `skipped`.

## config get / set / unset

```json
{"settings":{"country":"+687"}}
```

`get` sans nom renvoie tous les réglages ; réglage non défini → `null`.

## send (alias de contact)

Forme de la 001 avec `alias` et `name` ajoutés :

```json
{"result":"accepted","device":"AA:BB:CC:DD:EE:FF","alias":"michele","name":"Michèle","number":"+687000001","encoding":"gsm7","segments":1}
```

## send (groupe, immédiat)

```json
{"group":"famille","device":"AA:BB:CC:DD:EE:FF","encoding":"gsm7","segments":1,
 "sent":1,"rejected":0,"unknown":1,"not_sent":1,
 "results":[{"alias":"michele","number":"+687000001","result":"accepted"},
            {"alias":"paul","number":"+687000002","result":"unknown"},
            {"alias":"zoe","number":"+687000003","result":"not_sent"}]}
```

`result` : `accepted` | `rejected` | `unknown` | `not_sent`. Code de sortie : le pire
(3 > 1 > 0), voir [cli.md](./cli.md). Avec un code ≠ 0 l'objet ajoute `"error"` et `"code"`.

## send --queue (groupe)

```json
{"queued":true,"group":"famille","sms":[{…},{…}]}
```

## send --dry-run (groupe)

```json
{"dry_run":true,"group":"famille","encoding":"gsm7","segments":1,
 "recipients":[{"alias":"michele","name":"Michèle","number":"+687000001"}]}
```

## Erreurs

```json
{"error":"contact ou groupe introuvable : michel","code":2,"suggestions":["michele","michou"]}
{"error":"alias déjà utilisé : famille (groupe)","code":2}
{"error":"envoi à un groupe hors terminal : ajoute --force","code":2}
{"error":"le groupe famille est vide","code":2}
{"error":"envoi annulé","code":1}
```
