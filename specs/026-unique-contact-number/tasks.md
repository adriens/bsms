---
description: "Tasks for 026 — alias, numéro et e-mail uniques"
---

# Tasks: Un numéro, un seul contact (alias, numéro et e-mail uniques)

**Input**: `specs/026-unique-contact-number/` — plan.md, spec.md, research.md, data-model.md, contracts/cli.md, quickstart.md

**Tests**: inclus. La constitution exige `go test ./...` vert, et les tests de migration protègent les bases existantes. Données fictives (+6870000xx, exemple.nc) uniquement.

## Format: `[ID] [P?] [Story] Description`

## Phase 1: Setup

- [X] T001 Ajouter l'événement `contacts_merged` (libellé « contacts fusionnés », niveau warn, symbole ⇉) à `eventNames` et `eventKinds` dans journal.go, et à l'aide de `bsms events` si elle liste le catalogue (data-model.md, Événement contacts_merged)

---

## Phase 2: Foundational (bloque toutes les stories)

- [X] T002 Permettre une étape Go avant le SQL d'une migration : `migrationSteps map[int]func(*sql.Tx, *upgradeReport) error`, exécutée dans la transaction de `migrate` dans store.go, avec erreur « migration N : … ; la base n'a pas été modifiée » (research.md R2)
- [X] T003 Ajouter la migration 8 à `migrations` dans store.go : `DROP INDEX contact_number`, index unique sur `Contact.number`, index unique partiel sur `lower(Contact.email)` (data-model.md, Migration 8, Contact.number, Contact.email)
- [X] T004 Créer merge.go avec le type `upgradeReport` (Backup, File, Merges, Emails, `empty()`) et son rendu texte complet pour le fichier (data-model.md, UpgradeReport)

**Checkpoint**: une base saine passe au schéma 8 sans changement visible.

---

## Phase 3: User Story 1 — Refuser un numéro ou un e-mail déjà pris (P1) 🎯 MVP

**Goal**: ajout, modification, console et import refusent un numéro ou un e-mail pris, code 2, propriétaire nommé.

**Independent Test**: quickstart.md §1.

### Tests

- [ ] T005 [P] [US1] Tests dans contacts_test.go :
  - add et edit refusés pour un numéro pris ;
  - même règle pour un numéro local normalisé avec le pays réglé ;
  - e-mail pris, casse différente comprise ;
  - edit sans changer le numéro accepté ;
  - erreur venue de l'index (insertion directe concurrente) traduite.
- [ ] T006 [P] [US1] Tests dans contacts_cli_test.go : code 2, message qui nomme le propriétaire, `--json` avec `field` et `owner` (contracts/cli.md, Refus)
- [ ] T007 [P] [US1] Test dans vcard_test.go : fiche dont l'e-mail appartient à un autre contact ignorée avec « e-mail déjà présent : <alias> » ; `--replace` du même alias accepté

### Implementation

- [ ] T008 [US1] Dans contacts.go :
  - ajouter `takenError` (usage, code 2, champs `Field`, `Owner`) ;
  - ajouter `checkNumberFree(q, number, self)` et `checkEmailFree(q, email, self)`, ce dernier par `lower(email) = lower(?)` (research.md R6 ; data-model.md, Contact.number, Contact.email) ;
  - les appeler dans `addContact` et `updateContact`.
- [ ] T009 [US1] Traduire dans contacts.go une erreur `UNIQUE constraint failed` sur `contact.number` ou `lower(email)` en `takenError`, en relisant le propriétaire, dans `addContact` et `updateContact` (research.md R6)
- [ ] T010 [US1] Rendre `takenError` en JSON (`error`, `code`, `field`, `owner`) dans output.go, sur le modèle de `deleteError`
- [ ] T011 [US1] Ajouter `emailOwner` (base puis fichier, clé en minuscules) à `planImport` dans vcard.go et ignorer la fiche avec « e-mail déjà présent : <alias> » (research.md R7)
- [ ] T012 [US1] Vérifier que le formulaire de tui_form.go affiche le refus de `addContact`/`updateContact` sans fermer ; l'ajuster si besoin, avec un test dans tui_test.go

**Checkpoint**: US1 testable seule (quickstart §1).

---

## Phase 4: User Story 2 — Fusion automatique à la mise à jour (P1)

**Goal**: une base de schéma 7 avec doublons passe au schéma 8, avec les doublons fusionnés, une copie, un compte rendu et un événement.

**Independent Test**: quickstart.md §2, §3, §4.

### Tests

- [ ] T013 [P] [US2] Tests dans merge_test.go (base de schéma 7 construite avec `migrations[:7]`) :
  - contact le plus ancien gardé, départage par id ;
  - groupes réunis ;
  - champs vides complétés dans l'ordre d'ancienneté ;
  - valeurs en conflit abandonnées et listées ;
  - `client_id` repris sans heurter son index ;
  - refus de SMS à la date la plus ancienne ;
  - trois contacts sur un numéro ;
  - e-mail en double sur des numéros différents ;
  - historique `sms` et `inbox` intacts.
- [ ] T014 [P] [US2] Tests dans store_test.go :
  - copie `*.avant-fusion-*` et `.txt` en 0600 seulement s'il y a des doublons ;
  - événement `contacts_merged` (count, events) ;
  - échec forcé de l'étape qui laisse le schéma 7 intact ;
  - deuxième ouverture sans message ;
  - base saine sans copie.
- [ ] T015 [P] [US2] Tests dans cli_test.go : message une fois sur la sortie d'erreur. Nombres et chemins hors terminal ; détail sur un terminal simulé, numéros masqués avec `--mask` (contracts/cli.md, Mise à jour).

### Implementation

- [X] T016 [US2] Implémenter `mergeDuplicates(tx, report)` dans merge.go : fusion par numéro, puis e-mails en double (research.md R3 ; data-model.md, Fusion)
- [X] T017 [US2] Dans merge.go, insérer l'événement `contacts_merged` dans la transaction de migration, sans nom ni numéro (data-model.md, Événement contacts_merged)
- [X] T018 [US2] Dans store.go, avant la transaction de migration, lire `schema_version`. S'il est inférieur à 8 et qu'un numéro ou un e-mail est en double, faire `VACUUM INTO` vers `<db>.avant-fusion-<AAAAMMJJ-HHMMSS>`, puis `chmod 0600`. Si la transaction trouve des doublons sans copie, elle échoue (research.md R4).
- [X] T019 [US2] Dans store.go/merge.go, après le commit, écrire le compte rendu dans `<copie>.txt` (0600) et le garder dans `st.upgrade` (research.md R5)
- [ ] T020 [US2] Dans cli.go, afficher `st.upgrade` une fois dans `withStore` et `withExistingStore` : nombres et chemins ; détail seulement si `isTerminal(a.stderr)`, via `a.show()` pour `--mask` (contracts/cli.md)

**Checkpoint**: US2 testable seule (quickstart §2 à §4).

---

## Phase 5: User Story 3 — Plus d'expéditeur ambigu (P2)

**Goal**: un numéro désigne au plus un contact à la réception et pour le STOP.

**Independent Test**: quickstart.md §5.

- [X] T021 [US3] Simplifier `resolveSender`, `sender.label` et `applyStop` dans inbox.go : un contact au plus, plus de cas ambigu (research.md R8)
- [X] T022 [US3] Dans inbox_cli.go, `from.ambiguous` reste toujours `[]` ; retirer l'affichage ambigu de inbox_cli.go et tui_inbox.go
- [X] T023 [P] [US3] Marquer `from.ambiguous` obsolète (`deprecated: true`, description « toujours vide depuis 026 ») dans openapi.json
- [X] T024 [US3] Remplacer dans inbox_test.go, inbox_cli_test.go, tui_inbox_test.go et api_test.go les tests d'ambiguïté par : SMS et STOP d'un numéro connu attribués au contact, `ambiguous` vide

**Checkpoint**: plus aucune occurrence de « ambigu » hors JSON obsolète et specs.

---

## Phase 6: Polish

- [ ] T025 [P] README.md : règle d'unicité (alias, numéro, e-mail), refus, fusion à la mise à jour, copie et compte rendu, `ambiguous` obsolète
- [ ] T026 [P] specs/003-address-book/spec.md : noter sous l'edge case des doublons qu'il est remplacé par 026
- [ ] T027 [P] Vérifier que demo.go ne crée aucun doublon de numéro ni d'e-mail (test existant de démo vert)
- [ ] T028 Dérouler quickstart.md, puis `gofmt -l .`, `go vet ./...` et `go test ./...` (race compris), tout vert

---

## Dependencies & Execution Order

- Phase 1 → Phase 2 → US1, US2, US3.
- US1 et US2 sont indépendantes après la phase 2 (fichiers distincts, sauf store.go : T018 après T002/T003).
- US3 suppose l'index unique (T003) ; elle ne dépend pas de US1 ni de US2.
- T016 → T017 → T018 → T019 → T020.
- Polish en dernier.

## Parallel Example

```text
US1 : T005, T006, T007 ensemble ; puis T008 → T009 → T010 ; T011 en parallèle.
US2 : T013, T014, T015 ensemble ; puis T016 → T020.
```

## Implementation Strategy

- **MVP** : phases 1 et 2, puis US1 et US2 ensemble. Les deux sont nécessaires : l'index de la phase 2 ne passe pas sur une base qui a des doublons sans la fusion de US2.
- Ensuite : US3, puis Polish.
- Un commit par phase, PR unique, CI verte, « go », merge, tag.
