# Contrat CLI : Un numéro, un seul contact (026)

## Refus (contact add, contact edit, console, code 2)

```text
$ bsms contact add claire +687000001
bsms: numéro déjà utilisé par maman : modifie-le (bsms contact edit maman --number …) ou supprime-le (bsms contact rm maman)
$ echo $?
2
$ bsms contact edit papa --email Maman@Exemple.nc
bsms: e-mail déjà utilisé par maman : bsms contact edit maman --email …
```

`--json` :

```json
{"error": "numéro déjà utilisé par maman : …", "code": 2, "field": "number", "owner": "maman"}
```

`field` vaut `number` ou `email`.

## Import vCard

Fiche ignorée, note « e-mail déjà présent : maman » (comme « numéro déjà présent : … »).

## Mise à jour avec doublons (une fois, sortie d'erreur, toute commande)

Sur un terminal :

```text
bsms: mise à jour du carnet : 2 contacts fusionnés, 1 e-mail retiré
  +687000001 : papa gardé, mamie supprimé ; abandonné : note « voisine » (mamie)
  jean@exemple.nc : gardé par jean, retiré de jeanne
  copie de la base d'avant : /home/u/.config/bsms/bsms.db.avant-fusion-20270101-221500
  compte rendu : /home/u/.config/bsms/bsms.db.avant-fusion-20270101-221500.txt
```

Hors terminal (ex. `bsms serve`) : seulement la première ligne et les deux chemins.

Avec `--mask`, les numéros sont masqués à l'écran ; le fichier de compte rendu reste complet.

## Échec de la mise à jour (code 1)

```text
bsms: base de la file illisible : migration 8 : <cause> ; la base n'a pas été modifiée
```

## Réception

- Plus d'étiquette « (ambigu) ». `bsms inbox --json` et `GET /inbox` gardent `from.ambiguous`, toujours `[]` (obsolète).
- `bsms inbox stop <id>` n'a plus le cas « expéditeur ambigu ».

## Journal

`bsms events --name contacts_merged` : `⇉ contacts fusionnés` avec le nombre.
