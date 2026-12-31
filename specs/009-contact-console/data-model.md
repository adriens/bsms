# Data Model: Carnet et groupes dans la console

Aucune donnée stockée en plus : la base garde le schéma de la migration 4 (012). Les entités
ci-dessous n'existent qu'en mémoire, dans la console.

## Contact (existant, 012)

Champs, règles et messages : ceux de `specs/012-contact-fields/data-model.md` (Contact). La
console les lit avec `listContacts` / `getContact` et les écrit avec `addContact`,
`updateContact`, `removeContact` ; elle n'ajoute aucune règle.

## Groupe (existant)

`name` (règles de `bsms group create`), `description` (200 caractères au plus, une ligne),
membres. Écrit avec `createGroup`, `renameGroup`, `removeGroup`, `changeMembers`.

## tuiView (étendu, 008)

| Champ | Type | Règle |
|-------|------|-------|
| `kind` | texte | `file`, `history`, `dlq` (008), **`contacts`**, **`groups`** |
| `rows` | SMS | vues 1–3 seulement |
| `contacts` | contacts | vue contacts : `listContacts(filter)`, ordre du carnet (clé d'alias) |
| `groups` | groupes | vue groupes : `listGroups()` filtrés par nom/description (casse ignorée) |
| `filter` | texte | propre à chaque vue ; contacts : même filtre que `bsms contact list` |
| `cursor`, `offset` | entiers | la sélection suit l'identifiant du contact ou du groupe après rechargement |
| `headers`, `cells`, `widths` | — | rendus une fois par chargement ; colonnes vides retirées |

Colonnes, vue contacts : `NOM` (nom affiché calculé), `ALIAS`, `NUMÉRO`, `CLIENT`, `GROUPES`
(séparés par des virgules), `REFUS` (« refus » si le contact refuse les SMS).
Colonnes, vue groupes : `GROUPE`, `MEMBRES` (nombre), `DESCRIPTION`.

## tuiCounts (en-tête des onglets 4–5)

`contacts` (total, hors filtre), `optedOut` (contacts en refus), `groups` (total). Rechargés avec
la vue.

## tuiInput

Saisie d'une ligne : `runes []rune`, `pos int` (0 ≤ pos ≤ len). Texte inséré filtré par
`cleanText(…, false)` (pas de caractères de contrôle ni de retour à la ligne).

## tuiForm

| Champ | Type | Règle |
|-------|------|-------|
| `kind` | texte | `contact-add`, `contact-edit`, `group-create`, `group-rename` |
| `target` | texte | alias (contact) ou nom (groupe) à l'ouverture ; vide pour un ajout |
| `targetID` | entier | identifiant du contact édité, pour détecter sa disparition |
| `fields` | formField[] | ordre d'affichage ; contact : essentiels puis « Autres champs » |
| `focus` | entier | champ actif ; Tab/↓ suivant, Maj-Tab/↑ précédent, sans boucler hors limites |
| `offset` | entier | défilement quand le formulaire dépasse la hauteur |
| `optOut`, `optOutInitial` | booléens | case « refuse les SMS » (Espace la bascule) |
| `confirm` | texte | vide, `abandon` (Échap) ou `quit` (Ctrl-C) quand le formulaire est modifié |

### formField

| Champ | Type | Règle |
|-------|------|-------|
| `key` | texte | `alias`, `number`, `first_name`, `last_name`, `display_name`, `email`, `client_id`, `organization`, `title`, `birthday`, `language`, `note` ; groupe : `name`, `description` |
| `label` | texte | libellé français (« Alias », « Numéro », « Prénom », « Nom », « Nom affiché », « E-mail », « Identifiant client », « Organisation », « Fonction », « Anniversaire », « Langue », « Note ») |
| `input` | tuiInput | valeur en cours ; note multiligne affichée avec `⏎` (R4) |
| `initial` | texte | valeur à l'ouverture (vide pour un ajout) |
| `err` | texte | message de la règle du CLI, vide si valide |
| `hint` | texte | aperçu : `→ +687000001` (numéro), avertissement sans indicatif, nom affiché calculé |
| `required` | booléen | `alias`, `number`, `name` (groupe) |

Dérivés :
- `changed(f)` = `f.input ≠ f.initial` ; le formulaire est modifié si un champ ou la case l'est.
- `valid` = aucun `err`, champs requis non vides.
- Écriture (Ctrl-S, seulement si `valid`) :
  - `contact-add` → `contactInput` avec les champs non vides, `OptOut` si coché ;
  - `contact-edit` → `contactInput` avec les **seuls** champs changés (vide = effacer) et
    `OptOut` si la case a changé ;
  - `group-create` → `createGroup(name, description, nil)` ; `group-rename` → `renameGroup`.

### Transitions

```text
liste ──a/e──▶ formulaire ──Ctrl-S (valide)──▶ écrit ─▶ liste (sélection sur l'élément, état « … ajouté/modifié »)
                   │  └─Ctrl-S (erreur base)──▶ reste ouvert, erreur sur le champ ou dans l'état
                   ├─Échap (non modifié)──▶ liste
                   ├─Échap (modifié)──▶ « abandonner ? » ──o──▶ liste │ autre ──▶ formulaire
                   └─Ctrl-C (modifié)──▶ « abandonner et quitter ? » ──o──▶ quitte │ autre ──▶ formulaire
```

## tuiAction (étendu, 008)

`kind` gagne `contact-delete`, `contact-optout` (marquer ou lever selon l'état), `group-delete`,
avec `contact *contact` ou `group *group`. La confirmation rappelle : suppression → nom affiché,
alias, numéro, identifiant client, groupes ; refus → nom, numéro et annulation des SMS en attente
vers ce numéro au prochain envoi ; groupe → nom et nombre de membres conservés. « o » exécute,
toute autre touche annule.

## tuiMembers

Écran des membres d'un groupe : `group`, `contacts []contact` (tout le carnet, filtrable),
`member map[int64]bool`, `cursor`, `offset`, `filter`. Espace → `changeMembers` immédiat puis
rechargement.
