# Contract: CLI et comportement visible

## `bsms config set backup.schedule <valeur>`

| Saisie | Résultat |
|---|---|
| `"0 */3 * * *"`, `"0 2 * * *"`, `"30 1 * * 1-5"`, `"*/15 * * * *"` | accepté, code 0 |
| `@hourly`, `@daily`, `@weekly`, `off` | accepté, code 0 |
| `""` (ou `bsms config unset`) | retour au défaut `0 */3 * * *` |
| `"toutes les 3h"`, `"0 */3 * *"`, `"60 * * * *"`, `"0 */0 * * *"`, `"5-1 * * * *"` | refusé, code 2, ancien réglage gardé |

Message de refus (sortie d'erreur), sur le modèle des autres réglages :

```text
calendrier de sauvegarde invalide : "toutes les 3h" (5 champs cron : minute heure jour mois jour-semaine,
ou @hourly, @daily, @weekly, off ; ex. "0 */3 * * *" toutes les 3 h, "0 2 * * *" chaque jour à 2 h)
```

`bsms config` liste `backup.schedule` avec sa description ; `bsms config --help` l'explique
avec le défaut, `off` et le rattrapage.

## `bsms backup --help`

Mentionne : les copies programmées de `serve` (`backup.schedule`, toutes les 3 h par défaut),
la copie à chaque nouvelle version, les tags des noms, `backup.keep` à 56 par défaut et les 5
copies de version ou d'avant migration gardées à part.

## Ouverture de la base par une nouvelle version

- Succès : aucune sortie supplémentaire sur la sortie standard (les scripts ne changent pas) ;
  un événement `backup_done` est journalisé.
- Échec de la copie : code **1**, base non modifiée, message :

```text
sauvegarde de la base avant de passer à bsms 0.43.0 impossible : <cause> ; la base n'a pas été
modifiée. Libérez de la place ou vérifiez les droits du dossier des sauvegardes
(~/.local/share/bsms/backups, ou $XDG_DATA_HOME/bsms/backups), puis relancez.
```

## `bsms serve`

- Au démarrage puis chaque minute : copie `-auto` si la plus récente copie est antérieure au
  dernier créneau prévu.
- Réussite : événement `backup_done` ; ligne de log `base sauvegardée (<taille>)`.
- Échec : événement `backup_failed`, avertissement dans les logs ; `serve` continue.
- `backup.schedule` à `off` ou base de démo : aucune copie programmée.

## `/metrics` et tableau de bord

Aucune nouvelle mesure. `bsms_backup_keep` vaut 56 par défaut ; `bsms_backup_files` compte
toutes les copies, y compris les 5 copies protégées.
