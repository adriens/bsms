# Contrat CLI et API : `events.file`

## Réglage

```bash
bsms config set events.file ~/.local/share/bsms/events.jsonl   # active, à partir de maintenant
bsms config get events.file
bsms config set events.file ""                                 # désactive (le fichier reste)
```

- Chemin relatif : code 2, « fichier du journal invalide : "x" (un chemin absolu, ex.
  ~/.local/share/bsms/events.jsonl) ».
- Même chemin qu'`inbox.file` : code 2, « events.file et inbox.file doivent être deux fichiers
  différents ».

## Fichier

- Une ligne par événement : `{"seq":42,"time":"…","event":"sent","source":"serve","level":"info","queue":"default",…}`.
- Ordre croissant des `seq`, chacun une fois, à partir de l'activation.
- 0600, dossier 0700 créé si besoin ; jamais réécrit ni tronqué par bsms.

## Signalement

- stderr (CLI, humain et JSON) : `fichier du journal : <erreur>` à la première erreur d'une série.
- Événements `events_file_failed` (warn) et `events_file_missed` (warn, `count`).

## `bsms about` / `/health`

- `about` (partie journal) : `fichier ~/.local/share/bsms/events.jsonl`, et `en échec : <cause>`.
- `about --json` : `journal.file`, `journal.file_error`.
- `/health` : `events.file` (`true`/`false`) et `events.file_error` si échec, sans chemin.
