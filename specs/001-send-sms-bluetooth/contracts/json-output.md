# Contract: sortie `--json`

Un unique objet JSON, terminé par `\n`, sur stdout ; jamais de séquence ANSI. Codes de sortie identiques au mode humain.

## devices

```json
{"devices":[{"address":"AA:BB:CC:DD:EE:FF","name":"Pixel","connected":true}]}
```

## check

```json
{"device":"AA:BB:CC:DD:EE:FF","folders":["inbox","outbox","sent"]}
```

## send

```json
{"result":"accepted","device":"AA:BB:CC:DD:EE:FF","number":"+687123456","encoding":"gsm7","segments":1}
```

`result` vaut `accepted` (0). Les cas `refused` (1) et `unknown` (3) sont rendus comme erreurs (ci-dessous), avec les mêmes champs `result`, `device`, `number`, `encoding`, `segments`.

## send --dry-run

```json
{"dry_run":true,"number":"+687123456","encoding":"gsm7","segments":1,"bmessage":"BEGIN:BMSG\r\n…"}
```

## Erreur (toute commande)

```json
{"error":"numéro invalide : \"12+34\"","code":2}
{"error":"résultat inconnu : vérifie sur le téléphone avant de relancer","code":3,"result":"unknown","device":"AA:BB:CC:DD:EE:FF","number":"+687123456","encoding":"gsm7","segments":1}
```
