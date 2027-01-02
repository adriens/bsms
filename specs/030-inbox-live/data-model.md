# Data Model: SMS reçus en direct

Aucun changement de schéma.

## Réglage `inbox.file`

| Valeur | Effet |
|---|---|
| absent ou `""` | désactivé (défaut) |
| `/chemin/absolu.jsonl` | ajout d'une ligne par SMS nouveau |
| `~/x.jsonl` | enregistré développé : `/home/<user>/x.jsonl` |
| `relatif.jsonl` | refusé, code 2 |

## Ligne du fichier

L'objet `receivedJSON` de `inbox list --json` (`id`, `received_at`, `fetched_at`, `from`
{`sender`, `number`, `contact`, `ambiguous`}, `text`, `read`, `stop_request`,
`stop_applied_at`), sur une ligne terminée par `\n`. Le contact est celui du carnet au moment
de la relève.

## Événement `inbox_file_failed`

- Niveau `warn`, libellé « fichier des SMS reçus en échec », source de la relève.
- `cause` : erreur système (chemin avec `~`), jamais de numéro ni de texte.
- Au plus un par relève.

## Verrou `<db>.watch.lock`

- Fichier 0600 à côté de la base, `flock` exclusif tenu par `inbox fetch --watch`.
- Lu (tentative `LOCK_SH` non bloquante) par `inbox list --follow`.
