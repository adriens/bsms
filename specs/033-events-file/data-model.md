# Data Model: `events.file`

## Réglage `events.file`

- Table `setting`, nom `events.file`. Vide ou absent = désactivé.
- Valeur stockée : chemin absolu, `~` développé (comme `inbox.file`). Relatif → code 2.
- Même chemin (après développement) qu'`inbox.file` → code 2, dans les deux sens.

## Table `events_file` (migration 15)

| Colonne | Type | Sens |
|---|---|---|
| `id` | INTEGER PRIMARY KEY CHECK (id = 1) | une seule ligne |
| `path` | TEXT NOT NULL | chemin pour lequel le curseur vaut |
| `seq` | INTEGER NOT NULL | dernier `seq` écrit (ou présent au moment de l'activation) |
| `error` | TEXT | erreur en cours, NULL si la dernière écriture a réussi |
| `failed_at` | TEXT | début de la série d'échecs |

Transitions :

- activation / changement de chemin : `INSERT OR REPLACE (1, path, max(seq), NULL, NULL)` ;
- vidage réussi : `seq` = dernier écrit, `error` = NULL ;
- vidage en échec : `error` renseignée (première fois : événement `events_file_failed`) ;
- désactivation : ligne effacée.

## Événements ajoutés

| Nom | Niveau | Champs |
|---|---|---|
| `events_file_failed` | warn | `cause` (sans chemin personnel) |
| `events_file_missed` | warn | `count` = événements effacés avant d'être écrits |

## Ligne du fichier

L'objet `event` de `bsms events --json` (`seq`, `time`, `event`, `source`, `level`, `queue` et
les champs facultatifs), sur une ligne terminée par `\n`.
