---
description: "Tâches de la feature 004 : affichage animé de queue poll"
---

# Tasks: Affichage animé du traitement de la file

**Input**: `specs/004-poll-live-display/` (plan.md, spec.md, research.md, data-model.md, contracts/cli.md, quickstart.md)

**Tests**: inclus (constitution IV et SC-003/SC-006 exigent des vérifications automatisées).

**Organization**: par user story ; package `main` plat à la racine.

## Phase 1: Setup

- [X] T001 Vérifier la base verte avant modification : `gofmt -l . && go vet ./... && go test ./...` (racine du dépôt)

---

## Phase 2: Foundational (bloquant)

- [X] T002 Définir `liveStatus` et ses phases (`connecting`, `sending`, `waiting`, `retrying`, `stopping`) selon data-model.md `liveStatus.Phase`, `liveStatus.ID`, `liveStatus.Priority`, `liveStatus.Done`, `liveStatus.Total`, `liveStatus.Since`, `liveStatus.RetryAt` (aucun champ contact) dans live.go
- [X] T003 Implémenter `liveDisplay` (data-model.md `liveDisplay`) : `newLiveDisplay(w, now, width)` masque le curseur et lance la goroutine 100 ms ; `Set(liveStatus)` sous mutex ; `Println(line)` efface, écrit, redessine ; `Writer()` ligne à ligne pour `--verbose` ; `Stop()` idempotent (efface, `ESC[?25h`) ; spinner, troncature « … » à la largeur relue à chaque rendu (80 par défaut), couleurs via Lip Gloss (`NO_COLOR`) dans live.go (research R1, R4, R6, R7)
- [X] T004 Ajouter `liveEnabled(stderr, jsonMode, plain)` : faux si `--json`, `--plain`, `TERM=dumb` ou stderr hors terminal ; détection terminal injectable pour les tests, dans live.go (research R2)
- [X] T005 [P] Tests de l'afficheur : rendu par phase (textes de contracts/cli.md), troncature à la largeur, `NO_COLOR` sans séquence de couleur, `Println` ne casse pas la ligne, `Stop` deux fois sans panique et curseur rétabli, dans live_test.go

**Checkpoint** : afficheur autonome testé.

---

## Phase 3: User Story 1 - Suivre une passe en direct (P1) 🎯 MVP

**Goal**: `queue poll` dans un terminal montre connexion, envoi `#n (prio) n/N`, temps écoulé, une ligne ✓/✗ par SMS et un tableau final.

**Independent Test**: quickstart §1 avec `script` ; tests avec téléphone simulé et terminal simulé.

- [X] T006 [US1] Ajouter `pass.status func(liveStatus)` optionnel ; l'appeler avant la connexion (`connecting`), avant chaque envoi (`sending`, `Done`, `Total` = traités + `countActive`), sans jamais bloquer, dans queue.go (research R3)
- [X] T007 [US1] Formater les lignes d'événements définitives (`HH:MM:SS  symbole libellé  #n prio  cause`) à partir d'`event`, mêmes informations que `eventLabels`, dans live.go (research R4)
- [X] T008 [US1] Écrire le récapitulatif (data-model.md `sessionSummary.Sent`, `sessionSummary.Rejected`, `sessionSummary.Unknown`, `sessionSummary.Expired`, `sessionSummary.Pending`, `sessionSummary.Duration`) : tableau `writeTable` RÉSULTAT/NOMBRE + durée si stdout est un terminal, sinon la ligne actuelle, dans queue_cli.go (research R5)
- [X] T009 [US1] Dans `newQueuePollCmd` : option `--plain`, choix animé via `liveEnabled`, branchement `ps.status`/`ps.log`/`ps.verbose` sur l'afficheur, `defer Stop()`, récapitulatif en mode passe unique ; codes de sortie inchangés, dans queue_cli.go
- [X] T010 [P] [US1] Tests : la passe publie `connecting` puis `sending` avec `Done`/`Total` corrects (téléphone simulé) ; sortie animée d'une passe contient ✓ et tableau et aucun numéro/alias/texte (SC-006), dans queue_test.go

**Checkpoint** : MVP utilisable dans un terminal.

---

## Phase 4: User Story 3 - Journal stable pour scripts et service (P1)

**Goal**: hors terminal, `--json`, `--plain`, `TERM=dumb` : sortie identique à la v0.3.2.

**Independent Test**: quickstart §2.

- [X] T011 [US3] Tests de non-régression : pour une même séquence (passe unique et `--watch` avec `watchSleep`), stdout/stderr identiques avec et sans `--plain` hors terminal, avec `--json`, et avec `TERM=dumb` en terminal simulé ; aucune séquence `ESC`, dans queue_test.go (SC-003)
- [X] T012 [US3] Corriger tout écart révélé par T011 dans queue_cli.go

---

## Phase 5: User Story 2 - Surveiller la file en continu (P2)

**Goal**: `--watch` animé : attente avec durée, compte à rebours avant nouvel essai, retour du téléphone, récapitulatif de session à l'arrêt.

**Independent Test**: quickstart §3.

- [X] T013 [US2] Dans `watch`, publier `waiting` (avec `Since`) entre les passes, `retrying` avec `RetryAt` = maintenant + délai sur `connect_failed`, `stopping` à l'arrêt, dans queue.go (research R3)
- [X] T014 [US2] Cumuler `sessionSummary` à partir des événements de la session et lire `Pending` via `countActive` à l'arrêt ; afficher le récapitulatif après Ctrl-C/SIGTERM (contexte annulé), dans queue_cli.go (research R5, R6)
- [X] T015 [P] [US2] Tests : compte à rebours exact à 1 s près avec horloge injectée (SC-002), séquence waiting/retrying/stopping, cumul de session, curseur rétabli après annulation du contexte (SC-005), dans live_test.go et queue_test.go

---

## Phase 6: Polish

- [X] T016 [P] README : section « File d'attente » — affichage animé, `--plain`, cas du journal brut (hors terminal, `--json`, `TERM=dumb`), `NO_COLOR`, dans README.md (FR-013)
- [X] T017 [P] Mettre à jour l'aide longue de `queue poll` (animation, `--plain`) dans queue_cli.go
- [X] T018 Mesurer SC-004 : passe de 10 SMS simulés animée vs `--plain` (≤ 2 %), test ou benchmark dans queue_test.go
- [X] T019 `gofmt -l . && go vet ./... && go test ./...`, puis dérouler quickstart.md avec une base jetable et des numéros fictifs

---

## Dependencies & Execution Order

- Setup → Foundational (T002–T005) → US1 (T006–T010) → US3 (T011–T012) → US2 (T013–T015) → Polish.
- US3 dépend du choix de mode de T009 ; US2 réutilise l'afficheur et le récapitulatif de US1.
- Au sein d'une phase : queue.go avant queue_cli.go ; tests [P] dès que l'API existe.

## Parallel Example

```text
Après T004 : T005 (live_test.go) en parallèle de T006 (queue.go).
Polish : T016 (README.md) et T017 (queue_cli.go) en parallèle.
```

## Implementation Strategy

1. MVP = Phases 1–3 (passe animée) puis Phase 4 pour garantir la non-régression avant toute livraison.
2. Ajouter US2 (`--watch`), puis Polish ; PR unique → v0.4.0.
