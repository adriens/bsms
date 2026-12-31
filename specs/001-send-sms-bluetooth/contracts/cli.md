# Contract: interface en ligne de commande

```text
bsms devices                       [--json] [--verbose] [--timeout D]
bsms check  [--device MAC]         [--json] [--verbose] [--timeout D]
bsms send   [--device MAC] [--dry-run] <numéro> [texte|-]  [--json] [--verbose] [--timeout D]
bsms help [commande] | --help | -h
bsms --version | -v
bsms completion bash|zsh|fish|powershell|nushell
bsms man                           (caché)
```

- Options acceptées à n'importe quelle position ; `--` termine les options.
- `--device` : défaut `$BSMS_DEVICE`. `--timeout` : durée Go, défaut `30s`, borne toute la commande.
- `texte` = `-`, ou omis avec une entrée standard pipée/redirigée : lu sur l'entrée standard jusqu'à EOF (ex. `uptime | bsms send +687123456`). Omis avec une entrée terminal : code 2.

## Flux

| Flux | Contenu |
|---|---|
| stdout | résultat (humain coloré si TTY, ou JSON — indenté si TTY, compact sinon ; flux en JSON Lines —, ou bMessage brut en `--dry-run`) |
| stderr | erreurs (style Fang, hors `--json`), avertissement multi-SMS, trace `--verbose` |

## Codes de sortie

| Code | Sens |
|---|---|
| 0 | succès (`send` : accepté par le téléphone) |
| 1 | échec (téléphone absent/refus/BlueZ…) |
| 2 | usage : commande/option inconnue, mauvais nombre d'arguments, texte omis sans pipe, numéro ou texte invalide, texte de plus de 3 SMS |
| 3 | résultat inconnu (délai ou interruption pendant l'envoi) |

`bsms` seul (ou un groupe seul : `bsms queue`, `contact`, `group`, `config`) affiche l'aide
sur stdout, code 0 ; avec `--json`, c'est une erreur d'usage (code 2).

## Sortie humaine (exemples, couleurs omises)

```text
$ bsms devices
AA:BB:CC:DD:EE:FF	Pixel	connecté
$ bsms check
AA:BB:CC:DD:EE:FF : accès aux messages OK (dossiers : inbox, outbox, sent)
$ bsms send +687123456 "hello"
accepté par le téléphone pour +687123456 (livraison non garantie)
```

Avertissement (stderr, 2 ou 3 SMS) : `avertissement : texte de 3 SMS (ucs2), découpé par le téléphone`. Au-delà : `texte trop long : 5 SMS (maximum 3)`, code 2.
