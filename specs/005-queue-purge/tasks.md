---
description: "Tâches de la feature 005 : vider la file et effacer un SMS"
---

# Tasks: Vider la file et effacer un SMS

**Input**: `specs/005-queue-purge/` (plan.md, spec.md, research.md, data-model.md, contracts/cli.md, quickstart.md)

**Tests**: inclus (constitution IV ; SC-002, SC-004, SC-005 et FR-012 exigent des vérifications automatisées).

**Organization**: par user story ; package `main` plat à la racine.

## Phase 1: Setup

- [X] T001 Vérifier la base verte avant modification : `gofmt -l . && go vet ./... && go test ./...` (racine du dépôt)

---

## Phase 2: Foundational (bloquant)

- [X] T002 Ajouter `_pragma=secure_delete(1)` au DSN de `openStore` et une méthode `checkpoint()` (`PRAGMA wal_checkpoint(TRUNCATE)`, erreur « occupé » ignorée) dans store.go (research R4)
- [X] T003 Ajouter le helper de confirmation commun `requireConfirm(ctx, force, jsonMode, offTerminalMsg, ask func(*prompter) error)` : sans `--force`, `--json` ou `!interactive(a.stdin, stderr)` → `usagef(offTerminalMsg + " : ajoute --force")` ; sinon pose la question via `newPrompter` ; seules `o`/`oui` acceptent ; refus, fin d'entrée, Ctrl+C → erreur fournie (code 1) dans wizard.go (research R5)
- [X] T004 [P] Test : `secure_delete` actif sur une base ouverte par `openStore` (`PRAGMA secure_delete` vaut 1) dans store_test.go

**Checkpoint** : base et confirmation prêtes.

---

## Phase 3: User Story 1 - Vider la file d'un coup (P1) 🎯 MVP

**Goal**: `bsms queue purge [--force]` retire définitivement les SMS en attente annoncés.

**Independent Test**: 3 SMS en file sur base jetable, `queue purge` confirmé → `queue list` vide, une passe n'envoie rien.

### Tests

- [X] T005 [P] [US1] Tests store : `purgeTargets` compte par priorité (data-model.md `Cible du vidage.Pending`), renvoie `MaxID` et les `#n` `sending` (`Cible du vidage.Sending`) ; `purgeQueue(maxID, false)` supprime seulement `pending` avec `id <= maxID`, laisse `sending`, les SMS terminés et un SMS ajouté après l'instantané ; un SMS réservé par `claimNext` avant le `DELETE` n'est pas supprimé et un SMS supprimé n'est plus réservable (FR-012) ; `finish` sur un SMS supprimé ne recrée rien, dans store_test.go
- [X] T006 [P] [US1] Tests CLI : file vide → `file default déjà vide` code 0 sans `--force` même hors terminal ; terminal simulé + `o` → `3 SMS retirés de la file default` et `queue list` vide ; `n`/fin d'entrée → `vidage annulé, rien n'est effacé` code 1 et rien ne change ; hors terminal ou `--json` sans `--force` → code 2, rien ne change ; annonce `(urgent 1, high 0, low 2)` sur stderr ; `#n` en cours signalé ; SMS ajouté pendant la confirmation non retiré et signalé ; JSON conforme à contracts/cli.md ; aucune sortie ne contient numéro, alias ni texte, dans queue_test.go

### Implementation

- [X] T007 [US1] Implémenter `purgeTargets(all bool)` (transaction de lecture : `max(id)` de la file, nombres `pending` par priorité, avec `all` nombres par état final, `#n` `sending`) selon data-model.md `Cible du vidage.MaxID`, `Cible du vidage.Pending`, `Cible du vidage.Finished`, `Cible du vidage.Sending` dans store.go (research R3)
- [X] T008 [US1] Implémenter `purgeQueue(maxID int64, all bool)` : `DELETE FROM sms WHERE queue = ? AND id <= ? AND state IN (…) RETURNING id, state` (jamais `sending` ; `pending` seul sans `all`, plus `finalStates` avec `all`), puis `checkpoint()` ; renvoie le bilan data-model.md `Bilan de vidage.removed`, `Bilan de vidage.ids`, et `Bilan de vidage.remaining` via `countActive`, dans store.go (research R2, R3)
- [X] T009 [US1] Implémenter `newQueuePurgeCmd` (`--all`, `--force`, aucun argument) : `purgeTargets` → rien → message `déjà vide`/`rien à effacer` ; sinon annonce sur stderr (contracts/cli.md) + `requireConfirm` (« vider la file hors terminal ») ; `purgeQueue` ; sortie humaine ou JSON ; avertissements `#n en cours d'envoi : laissé en place` et `N SMS en attente ajoutés entre-temps : non retirés` sur stderr ; enregistrer dans `newQueueCmd` dans queue_erase.go

**Checkpoint** : US1 utilisable seule.

---

## Phase 4: User Story 2 - Effacer un SMS donné (P1)

**Goal**: `bsms queue delete <id>... [--force]` efface définitivement des SMS par numéro.

**Independent Test**: base jetable, effacer un SMS en attente puis un SMS de la DLQ ; absents de `list`, `history`, `dlq`.

### Tests

- [X] T010 [P] [US2] Tests store : `deleteSMS(ids)` efface `pending` et états finaux, refuse `sending` (« en cours d'envoi : attends la fin de l'envoi »), `#n introuvable` identique à `cancel`, SMS d'une autre file intouché ; effacer l'original d'un rejeu laisse le rejeu intact (`replay_of` à NULL) et inversement (FR-010), dans store_test.go
- [X] T011 [P] [US2] Tests CLI : SMS terminé seul → `#11 effacé` sans question ; en attente + terminal + `o` → effacé, + `n` → `effacement annulé, rien n'est effacé` code 1 et aucun SMS de la commande effacé ; en attente hors terminal / `--json` sans `--force` → code 2 ; `12` et `#12` acceptés, doublon traité une fois, numéro invalide → code 2 sans effet ; `#3 99 #4` → 3 et 4 effacés, `#99 introuvable`, `1 SMS sur 3 non effacé` code 1 ; un seul introuvable → même message et code que `queue cancel` ; JSON succès et échec conformes à contracts/cli.md ; aucune donnée de contact en sortie, dans queue_test.go

### Implementation

- [X] T012 [US2] Implémenter `deleteSMS(ids []int64)` : dans une transaction, pour chaque numéro `DELETE … WHERE id = ? AND queue = ? AND state <> 'sending' RETURNING id, state` ; absent → `get` pour distinguer introuvable / en cours ; renvoie data-model.md `Rapport d'effacement.deleted` et `Rapport d'effacement.failed`, puis `checkpoint()` dans store.go (research R6)
- [X] T013 [US2] Ajouter `deleteError{report}` (message `N SMS sur M non effacé(s)`, un seul échec → message de l'échec lui-même, code 1) et sa sortie JSON (`error`, `code`, `queue`, `deleted`, `failed`) dans output.go et queue_cli.go
- [X] T014 [US2] Implémenter `newQueueDeleteCmd` (`<id>...`, `--force`) : `parseID` sur tous (usage si un seul invalide), dédoublonnage ordonné, lecture des états via `get` ; si au moins un `pending` → `requireConfirm` (« effacer un SMS en attente hors terminal », question listant les `#n` en attente) ; `deleteSMS` ; `#n effacé` par succès sur stdout, échecs sur stderr, `deleteError` si échec ; enregistrer dans `newQueueCmd` dans queue_erase.go

**Checkpoint** : US1 et US2 utilisables.

---

## Phase 5: User Story 3 - Repartir d'un historique propre (P2)

**Goal**: `bsms queue purge --all` efface aussi l'historique et la DLQ, sans toucher aux contacts.

**Independent Test**: base jetable avec SMS envoyés, rejetés, en attente et contacts ; `purge --all --force` → `list`, `history`, `dlq` vides, contacts présents.

- [X] T015 [P] [US3] Tests : `purge --all` efface `pending` et états finaux (bilan par état, annonce par état non nul) mais laisse `sending` ; sans `--all`, historique et DLQ intacts ; contacts, groupes, membres et réglages identiques avant/après (SC-005), dans store_test.go et queue_test.go
- [X] T016 [US3] Compléter l'annonce et la sortie humaine de `--all` (`12 SMS effacés de la file default (en attente 3, envoyé 7, rejeté 2)`, libellés `stateLabels`) et le message `file default : rien à effacer` dans queue_erase.go

---

## Phase 6: Polish

- [X] T017 [P] Mettre à jour l'aide de `bsms queue` (`Short` avec delete, purge ; `Long` : `cancel` garde une trace, `delete`/`purge` suppriment définitivement, purge automatique inchangée) dans queue_cli.go
- [X] T018 [P] Documenter `queue purge [--all]` et `queue delete`, la confirmation, `--force`, la différence avec `queue cancel` et `BSMS_RETENTION`, et l'effacement réel (secure_delete) dans README.md (FR-013)
- [X] T019 Dérouler quickstart.md sur une base jetable (`BSMS_DB` temporaire, jamais la vraie base)
- [X] T020 Contrôles finaux : `gofmt -l .` vide, `go vet ./...`, `go test ./...`

---

## Dependencies & Execution Order

- Setup (T001) → Foundational (T002–T004) → US1, US2 (indépendantes entre elles) → US3 (étend `purge` de US1) → Polish.
- Dans chaque story : tests d'abord (doivent échouer), puis store, puis CLI.
- Fichiers partagés : store.go (T007, T008, T012), queue_cli.go (T009, T013, T014, T016, T017) → séquentiels.

## Parallel Opportunities

- T004 en parallèle de T003.
- US1 : T005 ∥ T006 ; US2 : T010 ∥ T011.
- Polish : T017 ∥ T018.

## Implementation Strategy

1. MVP : Phases 1–3 (`queue purge`) → vérifier l'Independent Test US1.
2. Ajouter US2 (`queue delete`), puis US3 (`--all`).
3. Polish, PR, CI, merge sur « go », release v0.5.0.
