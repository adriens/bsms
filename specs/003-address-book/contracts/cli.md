# Contract: interface en ligne de commande (carnet d'adresses)

Conventions de la 001/002 inchangées : résultats sur stdout, erreurs, avertissements et
questions sur stderr ; `--json` ([json-output.md](./json-output.md)) ; messages en français ;
codes 0 succès, 1 échec, 2 usage ou donnée invalide, 3 résultat inconnu, 4 SMS en attente.
`BSMS_DB` choisit la base. Exemples avec données fictives.

## Désigner un destinataire

`<destinataire>` = numéro (commence par `+`, un chiffre ou `(`, envoyé tel quel) **ou** nom :
alias de contact ou de groupe, insensible à la casse
(`^\p{L}[\p{L}\p{N}._-]{0,31}$`). Un numéro littéral n'ouvre pas la base.

## send (modifié)

```text
bsms send [--dry-run] [--queue [--priority P] [--ttl D]] [--force] [--json] <destinataire> [texte]
```

| Cas | Sortie / code |
|-----|---------------|
| alias de contact | `SMS accepté par le téléphone pour Michèle (+687000001)` (nom, sinon alias) ; 0/1/3 |
| alias + `--queue` | `SMS #12 mis en file pour Michèle (+687000001) …` ; 0 |
| alias inconnu | stderr `contact ou groupe introuvable : michel` + `vouliez-vous dire : michele, michou ?` + `ajoute-le : bsms contact add michel <numéro>` ; 2 ; rien envoyé |
| groupe, terminal | stderr : `Groupe famille : 3 destinataires` + une ligne `  michele  Michèle  +687000001` par membre + `Envoyer à ces 3 destinataires ? [o/N]` ; refus → `envoi annulé`, 1 |
| groupe hors terminal sans `--force` | `envoi à un groupe hors terminal : ajoute --force` ; 2 |
| groupe vide | `le groupe famille est vide` ; 2 |
| groupe immédiat | une ligne par membre : `✓ michele (+687000001) accepté`, `✗ paul (+687000002) rejeté`, `? zoe (+687000003) résultat inconnu`, `- léa (+687000004) non envoyé` ; puis bilan `2 acceptés, 0 rejeté, 1 inconnu, 1 non envoyé` ; code le pire (3 > 1 > 0) |
| groupe `--queue` | `3 SMS mis en file pour le groupe famille (#12 à #14)` ; 0 |
| groupe `--dry-run` | destinataires + encodage/segments, aucune question ; 0 |

`--force` : envoi à un groupe sans confirmation ; sans effet pour un contact ou un numéro.
Un texte lu sur stdin avec un groupe exige `--force` (stdin n'est plus un terminal).

## contact

```text
bsms contact add [<alias> <numéro>] [--name N] [--note T] [--group G]…
bsms contact list [fragment]
bsms contact show <alias>
bsms contact edit <alias> [--alias A] [--number N] [--name N] [--note T]
bsms contact rm <alias>
bsms contact import <fichier.vcf|-> [--dry-run] [--replace]
```

- `add` sans argument dans un terminal → assistant (ci-dessous) ; sans argument hors terminal
  → 2 : `assistant indisponible hors terminal : bsms contact add <alias> <numéro> [--name N]`.
  Succès : `contact michele ajouté : Michèle (+687000001)` ; numéro local sans indicatif →
  avertissement stderr. `--group` (répétable) ajoute aux groupes existants ; groupe inconnu → 2,
  rien n'est enregistré.
- `list` : tableau `ALIAS  NOM  NUMÉRO  GROUPES`, trié par alias ; `fragment` filtre sur alias,
  nom ou numéro (sous-chaîne, casse ignorée) ; vide → `aucun contact` (0).
- `edit` sans option → 2 ; `--name ""` / `--note ""` effacent le champ ; renommer garde les
  groupes.
- `rm` : `contact michele supprimé (retiré de : famille)` ; les SMS en file restent (FR-009).
- `import` : une ligne par fiche (`+ michele +687000001`, `= paul (remplacé)`,
  `! marie ignorée : alias déjà utilisé (contact)`) puis
  `2 ajoutés, 0 remplacé, 1 ignoré` (`--dry-run` : `essai à blanc : rien n'est enregistré`).
  Fichier illisible ou sans fiche vCard → 2.
- Alias introuvable (`show|edit|rm`) → 2 avec suggestions.

## group

```text
bsms group create [<nom> [alias…]] [--description T]
bsms group list
bsms group show <nom>
bsms group add <nom> <alias>…
bsms group remove <nom> <alias>…
bsms group rename <nom> <nouveau>
bsms group rm <nom>
```

- `create` sans argument dans un terminal → assistant ; hors terminal → 2.
- `add` : alias déjà membre → ignoré avec mention ; alias inconnu → 2, rien n'est ajouté.
- `rm` supprime le groupe, pas les contacts.
- `list` : `NOM  MEMBRES  DESCRIPTION`.

## config

```text
bsms config get [nom]
bsms config set <nom> <valeur>
bsms config unset <nom>
```

Réglage connu : `country` (indicatif, `^\+[1-9][0-9]{0,2}$`, ex. `+687`). Nom inconnu ou
valeur invalide → 2. `get` d'un réglage non défini : `country : (non défini)` (0). Changer
l'indicatif ne modifie pas les contacts existants.

## Assistant interactif (`contact add`, `group create` sans argument)

```text
Alias (ex. michele) : michele
Numéro (ex. +687000001) : 0639980001
  → +33639980001 (indicatif +33)
Nom affiché [facultatif] : Michèle
Note [facultatif] :
Groupes [facultatif, existants, séparés par des espaces] : famille

  alias  michele
  nom    Michèle
  numéro +33639980001
  groupes famille
Enregistrer ? [O/n]
```

Une réponse invalide est redemandée avec la règle ; Ctrl+C / Ctrl+D → `abandon, rien n'est
enregistré` (1). Pour un groupe : nom, description, puis membres (alias séparés par des
espaces, `?texte` pour chercher), récapitulatif.

## Complétion

`bsms completion bash|zsh|fish` (existant) ; Tab propose les alias et groupes pour `send`, les
alias pour `contact show|edit|rm`, les groupes puis les alias pour `group …`, et `country`
pour `config`. Aucune sortie en cas d'erreur de base.

## Aide

Chaque commande `contact`, `group`, `config` et `send` a une section `Example` avec des
données fictives (`michele`, `+687000001`, `famille`).
