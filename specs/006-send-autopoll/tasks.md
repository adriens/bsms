# Tasks: Envoi immédiat après mise en file

**Input**: Design documents from `specs/006-send-autopoll/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/cli.md, quickstart.md

**Tests**: demandés (principe IV, scénarios de test indépendants de la spec).

## Format: `[ID] [P?] [Story] Description`

## Phase 1: Setup

- [X] T001 Vérifier la base de départ : `go vet ./... && go test ./...` au vert sur la branche `006-send-autopoll`

---

## Phase 2: Foundational (bloquant)

- [X] T002 Ajouter `pass.lockWait` (data-model.md `pass.lockWait`) : attente du verrou bornée si > 0, `errTransferBusy` sans annulation du parent → `sum.busy = true`, `Pending` recompté, pas d'erreur (research.md R3) dans queue.go
- [X] T003 Faire renvoyer par `passSummary.err()` « n SMS encore en attente : un autre transfert Bluetooth est en cours » (`errPending`) quand `busy` (data-model.md `passSummary.busy`) dans queue.go
- [X] T004 Extraire `(a *app) runPass(ctx, st, lockWait, plain) (passSummary, error)` de `newQueuePollCmd`/`pollLive` (passe unique : affichage animé ou brut, récapitulatif stdout ; research.md R2) et faire utiliser `runPass` par `queue poll` sans changer sa sortie dans queue_cli.go
- [X] T005 Test : `queue poll` inchangé (tests existants au vert) et `pass.lockWait` avec verrou tenu par le test → retour borné, `busy`, code 4, aucun envoi dans queue_test.go

**Checkpoint**: passe mutualisée, `queue poll` identique.

---

## Phase 3: User Story 1 - Mettre en file et envoyer dans la foulée (P1) 🎯 MVP

**Goal**: `send --queue` enregistre puis lance une passe (toute la file).

**Independent Test**: base jetable, `fakePhone` joignable → `sent`, code 0 ; injoignable → `pending`, code 4.

### Tests

- [X] T006 [P] [US1] Tests `TestSendQueuePoll` : joignable (stdout = ligne « en file #n » + bilan, état `sent`, code 0), injoignable (état `pending`, code 4, indication « reste en file »), rejet (code 1), SMS plus ancien de priorité supérieure envoyé avant (FR-003), groupe (tous traités), aucune ligne de passe avec numéro/alias/texte dans queue_test.go
- [X] T007 [P] [US1] Test JSON : document `queued` + `sms` (+ `group`) + `poll` ; erreur de passe → `error`, `code`, `queued`, `sms`, `poll` (contracts/cli.md) dans queue_test.go

### Implementation

- [X] T008 [US1] Dans la branche `queued` de `send` : après `enqueueAll` commité, afficher la mise en file (texte) puis `runPass(ctx, st, opts.timeout, false)` ; code = `sum.err()` ; indication « le SMS reste en file : il partira à la prochaine passe (bsms queue poll, ou le service) » sur stderr si `errPending` (research.md R1, R4, R5) dans cli.go
- [X] T009 [US1] Sortie JSON combinée : refactorer `printQueued` pour produire le document v0.5.0 (map) réutilisable, y ajouter `poll` ; type `queuedPollError` (data-model.md `queuedPollError`) dans cli.go
- [X] T010 [US1] Branche JSON de `queuedPollError` dans `errorHandler` (`error`, `code`, champs de mise en file, `poll`) dans output.go
- [X] T011 [US1] Rappel « urgent » affiché seulement avec `--no-poll` ; `Short`/`Long`/`Example` de `send` et texte de l'option `--queue` mis à jour dans cli.go

**Checkpoint**: US1 livrable seule.

---

## Phase 4: User Story 2 - Seulement mettre en file (P1)

**Independent Test**: `send --queue --no-poll` → sortie v0.5.0, aucun appel au téléphone.

- [X] T012 [P] [US2] Tests : `--no-poll` (sortie texte et JSON identiques à la v0.5.0, `fakePhone` jamais appelé, rappel urgent présent), `--no-poll` sans `--queue` → code 2 dans queue_test.go
- [X] T013 [US2] Option `--no-poll` et validation `usagef("--no-poll n'a de sens qu'avec --queue")` (research.md R7) dans cli.go

---

## Phase 5: User Story 3 - Cohabiter avec le service (P2)

**Independent Test**: verrou tenu → retour en `--timeout`, code 4, aucun double envoi.

- [X] T014 [US3] Tests : verrou de transfert tenu par le test → `send --queue --timeout 300ms` rend la main, SMS `pending`, code 4, message « un autre transfert Bluetooth est en cours » ; SMS déjà `sent` par une autre passe non renvoyé dans queue_test.go

---

## Phase 6: Polish

- [X] T015 [P] README « File d'attente » : nouveau défaut (passe immédiate, toute la file), `--no-poll`, codes de sortie, retirer « Rien ne part tout seul » dans README.md
- [X] T016 [P] Aide de `queue` (`Long`) : mentionner que `send --queue` lance une passe dans queue_cli.go
- [X] T017 `gofmt -l .`, `go vet ./...`, `go test ./...` ; scénarios manuels de quickstart.md sur base jetable (pty pour l'affichage animé)
- [X] T018 Marquer les tâches terminées, commit, PR

---

## Dependencies & Execution Order

- Phase 2 (T002–T005) bloque tout.
- US1 (T006–T011) puis US2 (T012–T013) : même fichier cli.go, séquentiels ; US3 (T014) après T008.
- Polish après les stories.

## Parallel Opportunities

- T006, T007, T012 (tests, écrits avant l'implémentation).
- T015, T016.

## Implementation Strategy

MVP = Phases 1–3 (passe après mise en file) ; puis `--no-poll` (compatibilité scripts), test
de concurrence, documentation. Version cible : v0.6.0 (changement de comportement par défaut).
