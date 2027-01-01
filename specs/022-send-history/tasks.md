# Tasks: Tout envoi passe par la file

**Input**: Design documents from `specs/022-send-history/`
**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/cli.md, quickstart.md

**Tests**: demandés par la constitution (IV) : tests Go avec le faux téléphone, écrits ou adaptés avant le code de chaque histoire.

## Format: `[ID] [P?] [Story] Description`

## Phase 1: Setup

- [X] T001 Recenser les tests qui lancent `send` sans `--queue` ni `--dry-run` (`cli_test.go`, `queue_test.go`, `mask_test.go`, `contacts_cli_test.go`, `events_cli_test.go`, `serve_test.go`, `demo_test.go`) et les attentes de sortie directe (« accepté par le téléphone pour », JSON `result`, `groupReport`)

## Phase 2: Foundational

Aucune : `enqueueAll`, `printQueued` et `pollQueued` existent déjà.

## Phase 3: User Story 1 - `bsms send` met en file puis envoie aussitôt (P1) 🎯 MVP

**Goal**: tout `bsms send` réel suit le chemin de la file (contracts/cli.md, research.md R1, R2, R4).

**Independent Test**: `bsms send +687000001 "texte"` avec le faux téléphone : `en file #id`, envoi par la passe (`f.sent`), SMS à l'état `sent` en base, événements d'origine `cli`, code 0.

- [X] T002 [US1] Écrire `TestSendQueuesByDefault` dans `cli_test.go` : envoi simple (sortie `en file #`, puis la passe, `f.sent`, `queue history` à l'état envoyé, événements `cli`), priorité `low` par défaut (data-model.md `SMS de la file.priority`), téléphone injoignable (code 4, SMS `pending`), rejet (code 1, DLQ), inconnu (code 3, pas de renvoi), groupe (un SMS par membre, `group_name`), `--json` (`queued`/`sms`/`poll`), `--no-poll` / `--priority` / `--ttl` sans `--queue` acceptés, refusés avec `--dry-run` (code 2), `--dry-run` sans rien en file
- [X] T003 [US1] Dans `RunE` de send (`cli.go`) : `queued := !dryRun` pour le chemin d'envoi ; remplacer les refus « n'a de sens qu'avec --queue » par les refus avec `--dry-run` (research.md R2) ; garder l'erreur `--queue` + `--dry-run`
- [X] T004 [US1] Supprimer l'envoi direct de `send` et `sendGroup` dans `cli.go`, puis les types devenus inutiles (`sendError`, `sendDetails`, `groupReport`, `groupResult`, `groupSendError`) et leur rendu dans `output.go` (research.md R5) ; compilation et `go vet` verts
- [X] T005 [US1] Adapter les attentes des tests existants aux sorties de la file (research.md R6) dans `cli_test.go`, `queue_test.go`, `mask_test.go`, `contacts_cli_test.go`, `events_cli_test.go`, `serve_test.go`, `demo_test.go` (garde-fou démo : research.md R7) ; T002 vert

**Checkpoint**: tout envoi apparaît en base et dans le tableau de bord.

## Phase 4: User Story 2 - `--queue` reste accepté (P2)

**Goal**: `send --queue …` identique à `send …`.

**Independent Test**: mêmes sortie et code avec et sans `--queue`.

- [X] T006 [US2] Dans `TestSendQueuesByDefault` (`cli_test.go`) : `send --queue X` et `send X` donnent la même sortie (hors numéro de SMS) et le même code ; `--queue --dry-run` reste refusé (code 2)

## Phase 5: User Story 3 - `uptime | bsms send` t'envoie le résultat (P2)

**Goal**: sans argument, pipe → `phone.number` ; terminal → erreur en français (research.md R3, data-model.md « Arguments de send »).

**Independent Test**: `phone.number` réglé, `echo ok | bsms send` : ligne `→ à toi-même`, SMS en file vers ce numéro et envoyé.

- [X] T007 [US3] Écrire `TestSendNoArgs` dans `cli_test.go` : pipe avec `phone.number` (ligne `→ à toi-même`, `f.sent` = numéro|texte, `--json` sans ligne, `--mask` masqué, `--dry-run` vers ce numéro), pipe sans `phone.number` (consigne, code 2, rien en file, pas de base créée), terminal sans argument (message français, code 2), entrée vide (refus du texte vide)
- [X] T008 [US3] Dans `cli.go` : `Args` → `RangeArgs(0, 2)` ; étendre `selfTarget` au cas sans argument (stdin redirigé → `phone.number`, terminal → `usagef` « destinataire manquant … ») ; T007 vert

## Phase 6: Polish & Cross-Cutting Concerns

- [X] T009 [P] Aide de send dans `cli.go` : `Use` (formes avec et sans destinataire), `Long` (file par défaut, passe immédiate, codes 0/4/1/3, `--queue` accepté, pipe sans destinataire), options sans « (avec --queue) », exemples (`uptime | bsms send`)
- [X] T010 [P] README.md : section `bsms send` (file par défaut, codes, pipe sans destinataire), section file d'attente (`send --queue` → `send`), garde-fou démo, exemples JSON ; mention du changement de format de sortie
- [X] T011 gofmt, `task lint`, `go test -p 1 -count=1 .`
- [ ] T012 Validation manuelle quickstart.md (par l'utilisateur : envoi réel accepté par lui seul, constitution IV)

## Dependencies & Execution Order

- T001 → US1 (T002 → T003 → T004 → T005) → US2 (T006) et US3 (T007 → T008) → Polish.
- US2 et US3 indépendantes entre elles, toutes deux après US1 (même fonction `RunE`).
- T009 et T010 en parallèle.

## Parallel Example

```text
T009 aide de send (cli.go) ∥ T010 README.md
```

## Implementation Strategy

MVP = Phase 1-3 (tout envoi en file, visible dans le tableau de bord). US2, US3 et Polish dans la même PR, une seule release.
