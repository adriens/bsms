# Contract: onglets contacts et groupes de `bsms console`, `bsms contact console`

**Feature**: [spec.md](../spec.md) | **Data model**: [data-model.md](../data-model.md) |
**Base**: [008 contracts/cli.md](../../008-queue-tui/contracts/cli.md)

## Commandes

```text
bsms console                 # inchangé : s'ouvre sur l'onglet file
bsms contact console         # alias : bsms contact tui ; s'ouvre sur l'onglet contacts
```

`bsms contact console` accepte les mêmes options globales que `bsms console` (`--device`,
`--timeout` pour les passes lancées avec `p`).

### Refus (erreur d'usage, code 2)

| Cas | Message (stderr) |
|-----|------------------|
| `bsms contact console` hors terminal ou `--json` | `bsms contact console demande un terminal interactif : utilise bsms contact add, edit, rm, list et bsms group` |
| `--verbose` | `--verbose n'est pas disponible avec bsms contact console : la trace brouillerait l'écran` |

`bsms console` garde ses messages (008). Codes de sortie : ceux de 008.

## Onglets

| Onglet | Raccourci | Commande | Contenu |
|--------|-----------|----------|---------|
| file, historique, DLQ | `1`, `2`, `3` | `:file`, `:history`, `:dlq` | inchangés (008) |
| contacts | `4` | `:contacts`, `:contact` | carnet, ordre et filtre de `bsms contact list` |
| groupes | `5` | `:groups`, `:group` | groupes triés par nom |

Ligne « compteurs » dans les onglets 4 et 5 : `3 contacts · 1 refus · 2 groupes`.

## Onglet contacts

```text
─ contacts ───────────────────────────────────────────────────────────── 1/3 ─
  NOM              ALIAS      NUMÉRO      CLIENT    GROUPES  REFUS
> Jeanne Fictive   jeanne     +687000001  CRM-0001  famille
  Jean Exemple     jean       +687000002                      refus
```

| Touche | Action |
|--------|--------|
| Entrée | fiche complète (champs renseignés, refus et sa date, groupes, création, modification) |
| `a` | formulaire d'ajout |
| `e` | formulaire d'édition du contact sélectionné (liste ou fiche) |
| `x` | marquer ou lever le refus des SMS, avec confirmation |
| Suppr, Ctrl-D | supprimer, avec confirmation |
| `c`, `o`, `r` | `sans effet dans l'onglet contacts` (ligne d'état) |

Carnet vide : `carnet vide : a ajoute un contact, ou bsms contact import <fichier.vcf>`.

Confirmations :

```text
Supprimer Jeanne Fictive (jeanne, +687000001, client CRM-0001) ?
Il sera retiré des groupes : famille.
o : oui · autre touche : non
```

```text
Jeanne Fictive (+687000001) refusera les SMS.
Les SMS en attente vers ce numéro seront annulés au prochain envoi.
o : oui · autre touche : non
```

États après action : `jeanne ajouté (+687000001)`, `jeanne modifié`, `jeanne supprimé`,
`jeanne refuse les SMS`, `jeanne accepte de nouveau les SMS`, `abandonné`.

## Formulaire contact

```text
─ nouveau contact ─────────────────────── Tab/Maj-Tab : champ · Ctrl-S : enregistrer · Échap : annuler ─
  Alias               jeanne
  Numéro              00687000001▏     → +687000001
  Prénom              Jeanne
  Nom                 Fictive
  Nom affiché                          → Jeanne Fictive
  E-mail              jeanne@exemple   e-mail invalide : …
  Identifiant client  CRM-0001
  ── Autres champs ──
  Organisation, Fonction, Anniversaire (AAAA-MM-JJ ou --MM-JJ), Langue, [ ] refuse les SMS, Note
```

- Ordre : Alias, Numéro, Prénom, Nom, Nom affiché, E-mail, Identifiant client, puis « Autres
  champs » : Organisation, Fonction, Anniversaire, Langue, Refuse les SMS (case, Espace), Note.
- Erreurs : messages exacts des validateurs du CLI (`bsms contact add`/`edit`), à droite du champ.
- Touches : Tab/↓ champ suivant, Maj-Tab/↑ précédent, Entrée champ suivant, Ctrl-S enregistrer,
  Échap annuler ; dans un champ : ←/→, Début/Fin, Ctrl-A/Ctrl-E, Retour arrière, Suppr, Ctrl-U.
- Ctrl-S avec une erreur : refusé, focus sur le premier champ en erreur, état
  `corrige les champs signalés`.

## Onglet groupes

| Touche | Action |
|--------|--------|
| Entrée | membres du groupe : tous les contacts avec `[x]`/`[ ]`, `/` filtre, Espace coche/décoche (enregistré aussitôt), Échap retour |
| `a` | formulaire : Nom, Description |
| `e` | formulaire : nouveau nom |
| Suppr, Ctrl-D | supprimer, avec confirmation (`Supprimer le groupe famille ? Ses 2 contacts sont conservés.`) |

## Aide `?`

Liste les touches de l'onglet courant (et du formulaire s'il est ouvert), puis les touches
globales.

## Journaux

Aucune écriture sur stdout/stderr pendant la console, aucun journal ; les états ne sortent
jamais de l'écran.
