# Contract: `bsms send` forme courte

## Règle

`bsms send [options] <texte>` envoie à `phone.number` si, et seulement si :

1. un seul argument positionnel ;
2. l'entrée standard est un terminal ;
3. l'argument ne commence ni par `+`, ni par un chiffre, ni par `(` ;
4. l'argument n'est l'alias d'aucun contact ni groupe ;
5. `phone.number` est réglé.

Sinon : comportement actuel.

## Sorties

```text
$ bsms send "Réunion à 14 h"
→ à toi-même (+687 00.00.01)              # stderr, hors --json
✓ accepté par le téléphone …              # sortie actuelle d'un envoi à +687000001
```

- `--queue`, `--no-poll`, `--priority`, `--ttl`, `--dry-run` : comme pour `bsms send <phone.number> "texte"`, précédé de la ligne `→ à toi-même`.
- `--json` : document d'un envoi à ce numéro ; pas de ligne `→`.
- `--mask` : numéro masqué dans la ligne `→`.
- Codes de sortie : ceux de l'envoi correspondant.

## Sans `phone.number` (conditions 1 à 4 remplies)

```text
$ bsms send "Réunion à 14 h"
bsms: texte manquant : passe-le en argument ou via un pipe ; pour t'envoyer un SMS avec bsms send "texte" : bsms config set phone.number <numéro>
```

Code 2, rien n'est envoyé.

## `bsms setup`

`Essaie :` propose `bsms send "Test appairage bsms"` quand `phone.number` est réglé et que le SMS
de test n'a pas été accepté.
