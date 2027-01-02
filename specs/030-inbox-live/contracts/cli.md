# CLI Contract: SMS reçus en direct

## `bsms inbox list --follow`

```text
bsms inbox list --follow [--from X]… [--unread] [--stop] [--since D] [--limit N] [--json] [--mask]
```

- Affiche les SMS retenus (au plus `--limit`, 20 par défaut), les plus anciens d'abord, une ligne
  chacun (`15:04  expéditeur  texte  ⚑ désinscription`), puis chaque nouveau SMS retenu.
- `--json` : une ligne JSON par SMS, l'objet de `inbox list --json` (pas d'enveloppe
  `sms`/`total`).
- Ne marque rien lu, ne relève pas.
- stderr, une fois au démarrage (hors `--json`, et aussi avec `--json`) :
  - réception désactivée : `réception désactivée : bsms config set inbox.enabled true` ;
  - sinon, sans `serve` ni `inbox fetch --watch` : `aucune relève en cours : lance bsms serve ou
    bsms inbox fetch --watch`.
- Codes : 0 à Ctrl-C ; 2 pour `--follow` avec `--until` (`--until et --follow sont
  incompatibles`) ; 1 pour une erreur de base.

## Réglage `inbox.file`

```bash
bsms config set inbox.file ~/.local/share/bsms/inbox.jsonl
bsms config set inbox.file ""        # désactive
bsms config unset inbox.file         # désactive
```

- Chemin relatif : `fichier des SMS reçus invalide : "x" (un chemin absolu, ex. ~/.local/share/bsms/inbox.jsonl)`, code 2.
- Écrit par `bsms serve`, `bsms inbox fetch`, `bsms inbox fetch --watch`, pour chaque SMS
  nouveau.
- Échec : `inbox_file_failed` au journal ; `inbox fetch` affiche sur stderr
  `fichier des SMS reçus : <cause>` ; le code de sortie ne change pas.

## `bsms about`

Section réception : ligne `fichier` avec le chemin (`~` abrégé) quand le réglage est actif ;
JSON : `inbox.file`.
