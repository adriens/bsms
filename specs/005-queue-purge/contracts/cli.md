# CLI Contract: `queue purge` et `queue delete`

Toutes les sorties ne contiennent que des `#n`, états, priorités et nombres (FR-011).
Questions et avertissements sur stderr ; résultats sur stdout.

## `bsms queue purge [--all] [--force]`

Supprime définitivement les SMS en attente de la file `default` ; avec `--all`, aussi les SMS
terminés (historique et DLQ). Les SMS en cours d'envoi restent.

| Situation | Sortie | Code |
|-----------|--------|------|
| rien à supprimer | stdout `file default déjà vide` (avec `--all` : `file default : rien à effacer`) | 0 |
| terminal, sans `--force` | stderr : annonce puis `Vider la file default ? [o/N] ` | — |
| accepté (`o`/`oui`) ou `--force` | stdout `3 SMS retirés de la file default` ; avec `--all` : `12 SMS effacés de la file default (3 en attente, 7 envoyés, 2 rejetés)` | 0 |
| refus, fin d'entrée, Ctrl+C | erreur `vidage annulé, rien n'est effacé` | 1 |
| hors terminal ou `--json`, sans `--force` | erreur d'usage `vider la file hors terminal : ajoute --force` | 2 |
| SMS en cours laissé | stderr `#5 en cours d'envoi : laissé en place` | inchangé |
| SMS ajoutés pendant la confirmation | stderr `2 SMS en attente ajoutés entre-temps : non retirés` | inchangé |

Annonce (stderr) :

```text
File default : 3 SMS en attente (1 urgent, 0 high, 2 low)
                7 SMS envoyés, 2 rejetés          # avec --all seulement, états non nuls
                #5 en cours d'envoi : laissé en place
```

JSON (`--json --force`) :

```json
{"queue":"default","all":false,"removed":{"pending":3},"ids":[1,2,3],"sending":[],"remaining":0}
```

## `bsms queue delete <id>... [--force]`

Efface définitivement les SMS désignés (`12` ou `#12`), en attente ou terminés ; doublons
ignorés.

| Situation | Sortie | Code |
|-----------|--------|------|
| numéro invalide | erreur d'usage `identifiant invalide : "x"`, rien n'est fait | 2 |
| uniquement des SMS terminés | stdout `#11 effacé` par SMS, sans question | 0 |
| au moins un en attente, terminal, sans `--force` | stderr `Effacer les SMS en attente #12, #14 ? [o/N] ` | — |
| refus | erreur `effacement annulé, rien n'est effacé` (aucun SMS de la commande effacé) | 1 |
| en attente, hors terminal ou `--json`, sans `--force` | erreur d'usage `effacer un SMS en attente hors terminal : ajoute --force` | 2 |
| introuvable | stderr `#99 introuvable` (même message que `cancel`), les autres traités | 1 |
| en cours d'envoi | stderr `#5 en cours d'envoi : attends la fin de l'envoi`, les autres traités | 1 |

Un seul numéro en échec : message identique à `queue cancel`. Plusieurs : un `#n effacé` par
succès sur stdout, une ligne par échec, puis l'erreur `1 SMS sur 3 non effacé`.

JSON succès :

```json
{"queue":"default","deleted":[{"id":11,"state":"rejected"},{"id":12,"state":"pending"}]}
```

JSON avec échec (code 1) :

```json
{"error":"1 SMS sur 3 non effacé","code":1,"queue":"default","deleted":[{"id":11,"state":"rejected"}],"failed":[{"id":99,"error":"#99 introuvable"}]}
```

## Aide de `bsms queue`

`Short` : `Gère la file d'attente des SMS (list, history, dlq, poll, cancel, priority, replay,
delete, purge)`. Le `Long` précise : `cancel` garde une trace (état annulé), `delete`/`purge`
suppriment définitivement, la purge automatique (`BSMS_RETENTION`) est inchangée.
