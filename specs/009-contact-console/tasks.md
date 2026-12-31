# Tasks: Carnet et groupes dans la console

**Input**: Design documents from `specs/009-contact-console/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/cli.md, quickstart.md

**Tests**: demandés (FR-019, principe IV) : le modèle de la console est piloté par messages
clavier sans terminal (`newTestTUI` de tui_test.go), sur bases temporaires, données fictives
uniquement (+68700000x, `example.nc`, `CRM-0001`) ; aucune passe (`p`) ni téléphone.

## Format: `[ID] [P?] [Story] Description`

---

## Phase 1: Setup

- [ ] T001 Vérifier la base de départ : `task lint test` au vert sur la branche `009-contact-console` (rebasée sur main, 012 inclus)

---

## Phase 2: Foundational (bloquant)

**Purpose**: onglets, aiguillage des touches et saisie de texte, dont dépendent toutes les histoires.

- [ ] T002 Ajouter les vues `viewContacts`/`viewGroups` (constantes, `tuiViewTitles`, touches `4`/`5`, commandes `:contacts`/`:contact`/`:groups`/`:group`, message de commande inconnue) dans tui.go et la barre d'onglets 1–5 dans tui_view.go (research.md R1 ; data-model.md `tuiView.kind`)
- [ ] T003 Étendre `tuiView` avec `contacts []contact` et `groups []group`, une méthode `len()` utilisée par la navigation, `scroll`, `listLines` et la sélection ; `reload` aiguille par `kind` et fait suivre la sélection par identifiant (data-model.md `tuiView.contacts`, `tuiView.groups`, `tuiView.cursor`) dans tui.go
- [ ] T004 Aiguiller les touches d'action par onglet dans `key` de tui.go : `c`/`o`/`r` réservés aux vues 1–3, message `sans effet dans l'onglet contacts|groupes` sinon ; Suppr/Ctrl-D, `a`, `e`, `x`, Entrée et Espace délégués aux handlers du carnet (research.md R2 ; contracts/cli.md)
- [ ] T005 Faire prendre l'onglet de départ à `runTUI(ctx, st, start)` et `newTUIModel` dans tui.go ; `bsms console` passe `viewQueue` (research.md R9)
- [ ] T006 [P] Créer `tuiInput` (runes + curseur ; insertion filtrée par `cleanText`, ←/→, Début/Fin, Ctrl-A/Ctrl-E, Retour arrière, Suppr, Ctrl-U, collage `tea.PasteMsg` sans retours à la ligne) et son rendu avec curseur dans tui_form.go (research.md R3 ; data-model.md `tuiInput.runes`, `tuiInput.pos`)
- [ ] T007 [P] Tests fondation dans tui_test.go : `4`/`5`/`1` et `:contacts`/`:groups` changent d'onglet, filtre propre à chaque onglet, `c` dans l'onglet contacts n'ouvre aucune confirmation ; tests unitaires de `tuiInput` (édition au milieu, Ctrl-U, caractères de contrôle ignorés, accents et emoji)

**Checkpoint**: `task lint test` au vert ; les onglets 1–3 se comportent comme avant (tests 008 inchangés).

---

## Phase 3: User Story 1 - Parcourir et retrouver un contact (Priority: P1) 🎯 MVP

**Goal**: liste du carnet, filtre, fiche complète, compteurs, carnet vide, `bsms contact console`.

**Independent Test**: 3 contacts fictifs → `bsms contact console` → `/CRM-0001` → Entrée → fiche correcte.

- [ ] T008 [P] [US1] Tests dans tui_contacts_test.go : liste (colonnes NOM/ALIAS/NUMÉRO/CLIENT/GROUPES/REFUS, ordre de `contact list`, colonnes vides retirées), filtre identique à `listContacts` (alias, nom, organisation, numéro, identifiant client), fiche (champs renseignés seulement, date du refus, groupes, dates), compteurs `3 contacts · 1 refus · 2 groupes`, carnet vide, rafraîchissement après écriture par une autre connexion
- [ ] T009 [P] [US1] Tests dans contacts_cli_test.go : `bsms contact console` hors terminal et avec `--json` → code 2 et message de contracts/cli.md ; `--verbose` → code 2
- [ ] T010 [US1] Charger la vue contacts (`listContacts(filter)` + groupes) et la vue groupes (`listGroups`, filtre insensible à la casse sur nom et description) dans `reload` de tui.go ; compteurs du carnet `tuiCounts` (data-model.md `tuiCounts.contacts`, `tuiCounts.optedOut`, `tuiCounts.groups` ; research.md R7)
- [ ] T011 [US1] Rendre les cellules des vues contacts et groupes (data-model.md `tuiView.headers`, colonnes ; nom affiché `label()`, textes passés par `cleanText`, `refus` en couleur) et la ligne « compteurs » des onglets 4–5 dans tui_view.go
- [ ] T012 [US1] Fiche contact (Entrée, Échap retour) avec tous les champs renseignés, refus et sa date en heure locale, groupes, création et modification ; message de carnet vide de contracts/cli.md, dans tui_contacts.go et tui_view.go
- [ ] T013 [US1] Ajouter `bsms contact console` (alias `tui`) dans contacts_cli.go : refus `--verbose`, `--json` et hors terminal avec les messages de contracts/cli.md, puis `runTUI(…, viewContacts)` ; exemples fictifs dans l'aide

**Checkpoint**: le carnet se parcourt et se filtre dans la console ; MVP livrable.

---

## Phase 4: User Story 2 - Ajouter et modifier un contact dans un formulaire (Priority: P1)

**Goal**: formulaire complet, validé à la frappe, n'écrivant que les champs changés.

**Independent Test**: ajout puis édition par le formulaire → `bsms contact show` reflète les valeurs.

- [ ] T014 [P] [US2] Tests dans tui_contacts_test.go : ajout (`a`, saisie, Ctrl-S → contact en base, sélectionné, état `… ajouté (+687000001)`) ; aperçu `→ +687000001` avec indicatif `+687` et avertissement sans indicatif ; nom affiché calculé ; chaque règle refusée par le CLI l'est par le formulaire avec le même message (alias mal formé, alias pris par un groupe, numéro, e-mail, identifiant client pris, anniversaire, langue, longueur) ; Ctrl-S refusé avec focus sur le premier champ en erreur ; édition partielle (champ vidé effacé, note posée par une autre connexion conservée) ; contact supprimé ailleurs → erreur, rien créé ; Échap modifié → confirmation ; Ctrl-C modifié → confirmation de sortie, rien écrit ; note multiligne intacte si non touchée
- [ ] T015 [US2] Créer `tuiForm` et `formField` dans tui_form.go : construction `contact-add`/`contact-edit` dans l'ordre de contracts/cli.md (essentiels, puis « Autres champs »), valeurs initiales depuis le contact (note multiligne affichée avec `⏎`), focus et défilement (data-model.md `tuiForm.kind`, `tuiForm.target`, `tuiForm.targetID`, `tuiForm.fields`, `tuiForm.focus`, `tuiForm.offset`, `formField.key`, `formField.label`, `formField.initial`, `formField.required` ; research.md R4)
- [ ] T016 [US2] Valider à chaque frappe avec les validateurs du CLI (`validAlias`, `normalizeContactNumber` avec l'indicatif, `fieldRules(now)`), aperçus du numéro et du nom affiché, unicités (`checkFree`, `checkClientIDFree`) en quittant le champ (data-model.md `formField.err`, `formField.hint` ; research.md R5) dans tui_form.go
- [ ] T017 [US2] Enregistrer par Ctrl-S : `addContact` ou `updateContact(target, seuls champs changés)` (vide = effacer, `OptOut` si la case a changé), erreurs de la base ramenées sur le champ ou l'état, rechargement explicite et sélection du contact (data-model.md `tuiForm.optOut`, `tuiForm.optOutInitial`, dérivés `changed`/`valid` ; research.md R5, R6) dans tui_form.go et tui_contacts.go
- [ ] T018 [US2] Touches du formulaire (Tab/↓/Entrée suivant, Maj-Tab/↑ précédent, Espace sur la case, Ctrl-S, Échap) et confirmations `abandonner ?` / `abandonner la saisie et quitter ?` (data-model.md `tuiForm.confirm`, transitions ; research.md R8) dans tui_form.go ; `a` et `e` (liste ou fiche) ouvrent le formulaire dans tui_contacts.go
- [ ] T019 [US2] Rendu du formulaire (titre, aide des touches, libellés alignés, erreur ou aperçu à droite, champ actif en surbrillance, défilement si plus haut que l'écran) dans tui_form.go et branchement dans `screen` de tui_view.go

**Checkpoint**: ajout et édition complets depuis la console.

---

## Phase 5: User Story 3 - Gérer le refus des SMS d'un contact (Priority: P2)

**Goal**: `x` marque ou lève le refus, avec confirmation.

**Independent Test**: `x` → `o` → `contact show` montre le refus et sa date ; `x` → `o` → levé.

- [ ] T020 [P] [US3] Tests dans tui_contacts_test.go : confirmation de marquage (nom, numéro, annulation au prochain envoi) et de levée, « o » applique, autre touche abandonne, date du refus posée, état affiché ; aucun SMS en file modifié par la console
- [ ] T021 [US3] Action `contact-optout` (data-model.md `tuiAction.kind`) : confirmation de contracts/cli.md puis `updateContact(alias, {OptOut})`, rechargement, dans tui_contacts.go et `confirmLines` de tui_view.go

---

## Phase 6: User Story 4 - Supprimer un contact (Priority: P2)

**Goal**: Suppr/Ctrl-D supprime le contact sélectionné après confirmation.

**Independent Test**: supprimer un membre de groupe → absent du carnet et du groupe ; SMS en file inchangés.

- [ ] T022 [P] [US4] Tests dans tui_contacts_test.go : confirmation (nom affiché, alias, numéro, identifiant client, groupes), « o » supprime et la sélection passe à la voisine, autre touche annule, SMS en file inchangés
- [ ] T023 [US4] Action `contact-delete` (data-model.md `tuiAction.kind`) : confirmation de contracts/cli.md puis `removeContact`, rechargement, dans tui_contacts.go et tui_view.go

---

## Phase 7: User Story 5 - Gérer les groupes (Priority: P3)

**Goal**: créer, renommer, supprimer un groupe et cocher ses membres.

**Independent Test**: créer un groupe, cocher 2 contacts, en décocher 1 → `bsms group show` correct.

- [ ] T024 [P] [US5] Tests dans tui_contacts_test.go : création (nom invalide ou déjà pris par un alias → erreur du CLI), renommage, suppression avec confirmation (contacts conservés), écran des membres (`[x]`/`[ ]`, filtre, Espace enregistre aussitôt, Échap retour)
- [ ] T025 [US5] Formulaires `group-create` (Nom, Description) et `group-rename` (Nom) avec les règles de `bsms group` (data-model.md `tuiForm.kind`, `formField.key` `name`/`description`) dans tui_form.go ; `a`/`e` dans l'onglet groupes dans tui_contacts.go
- [ ] T026 [US5] Action `group-delete` (confirmation de contracts/cli.md, `removeGroup`) dans tui_contacts.go
- [ ] T027 [US5] Écran des membres `tuiMembers` (data-model.md `tuiMembers.group`, `tuiMembers.contacts`, `tuiMembers.member`, `tuiMembers.filter` ; research.md R10) : rendu avec cases, filtre, Espace → `changeMembers`, rechargement, dans tui_contacts.go et tui_view.go

---

## Phase 8: Polish & Cross-Cutting

- [ ] T028 Aide `?` par onglet (touches de l'onglet, du formulaire s'il est ouvert, puis globales) et `tuiHints` dans tui_view.go ; `Long` de `bsms console` (onglets 4–5, touches) dans tui.go
- [ ] T029 [P] README.md : onglets contacts et groupes, touches, formulaire, `bsms contact console`
- [ ] T030 [P] Test de non-fuite : aucune écriture sur stdout/stderr pendant une session avec ajout/édition (alias, numéro, e-mail, `CRM-` absents) dans tui_contacts_test.go
- [ ] T031 Test de performance : 1 000 contacts fictifs, chargement + filtre < 0,5 s (SC-005) dans tui_contacts_test.go
- [ ] T032 Dérouler quickstart.md sur une base temporaire (sans `p`), corriger les écarts
- [ ] T033 `task lint test build` et `go test -race ./...` au vert

---

## Dependencies & Execution Order

- Phase 1 → Phase 2 (bloquant) → US1 → US2 → (US3, US4, US5 indépendantes entre elles) → Polish.
- US2 dépend de US1 (sélection, rechargement) et de T006 (`tuiInput`).
- US3 et US4 ne dépendent que de US1 ; US5 dépend de T015 (formulaire générique) pour T025.
- Dans chaque histoire : tests [P] d'abord (doivent échouer), puis implémentation.

## Parallel Opportunities

- T006 et T007 (fichiers distincts) en parallèle de T002–T005.
- T008 et T009 en parallèle ; T014, T020, T022, T024 s'écrivent en parallèle (même fichier de tests,
  sections distinctes : à fusionner avec soin).
- T029 et T030 en parallèle de T028.

## Implementation Strategy

1. MVP : Phases 1–3 (parcours, filtre, fiche, `bsms contact console`).
2. Puis US2 (le cœur de la demande : édition facile).
3. Puis US3, US4, US5, puis Polish et release (0.15.0).
