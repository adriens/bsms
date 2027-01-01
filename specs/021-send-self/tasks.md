# Tasks: Envoi à soi-même (`bsms send "texte"`)

**Input**: Design documents from `specs/021-send-self/`
**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/cli.md, quickstart.md

**Tests**: demandés par la constitution (IV) et SC-002 : tests Go avec le faux téléphone, écrits avant le code de chaque histoire.

## Format: `[ID] [P?] [Story] Description`

## Phase 1: Setup

- [ ] T001 Relire `readText`, le début de `RunE` de send et les tests d'envoi existants (`cli_test.go`, recherche « texte manquant » / `send`) pour repérer les fixtures (faux téléphone, `e.run`, réglages)

## Phase 2: Foundational

- [ ] T002 Ajouter dans `output.go` la variable `stdinTerminal = func(r io.Reader) bool { return isTerminal(r) }` et l'utiliser dans `readText` de `cli.go` (research.md R3) ; suite existante verte

**Checkpoint**: le terminal d'entrée est simulable dans les tests.

## Phase 3: User Story 1 - S'envoyer un SMS sans ressaisir son numéro (P1) 🎯 MVP

**Goal**: `bsms send "texte"` envoie à `phone.number` selon contracts/cli.md.

**Independent Test**: `phone.number` réglé, stdin terminal simulé, `bsms send "texte"` : ligne `→ à toi-même`, un envoi `+687000009|texte` sur le faux téléphone.

- [ ] T003 [US1] Écrire `TestSendSelf` dans `cli_test.go` : envoi direct (ligne `→ à toi-même (+687 00.00.09)` sur stderr, `sent` = numéro|texte, sortie d'un envoi au numéro), `--dry-run` (bMessage au numéro), `--queue --no-poll` (SMS en file au numéro), `--json` (pas de ligne `→`), `--mask` (numéro masqué dans la ligne), `-- "-1 °C"`
- [ ] T004 [US1] Dans `TestSendSelf` : formes inchangées : alias de contact et de groupe connus (erreur « texte manquant » au terminal), argument semblable à un numéro, stdin redirigé (`uptime | bsms send alias`), deux arguments ; sans `phone.number` : erreur code 2 avec la consigne `bsms config set phone.number <numéro>`, rien envoyé ; sans base : consigne, aucune base créée (FR-006)
- [ ] T005 [US1] Implémenter `selfTarget` dans `cli.go` (research.md R1-R2, data-model.md « Arguments de send réécrits ») : conditions du contrat via `withExistingStore`, `findContact`, groupe par `aliasKey`, `getSetting(phoneNumberS)` ; réécrire `args` et poser `self` au début de `RunE`, avant `readText`
- [ ] T006 [US1] Afficher `→ à toi-même (<numéro>)` sur stderr hors `--json`, avant l'envoi, la mise en file ou l'essai à blanc, numéro via `formatNumber` puis `a.show().number` (research.md R4) dans `cli.go`
- [ ] T007 [US1] Compléter l'erreur « texte manquant » quand la forme courte était visée sans `phone.number` (research.md R5) dans `cli.go` ; T003-T004 verts

**Checkpoint**: US1 complète et testée.

## Phase 4: User Story 2 - La fin de setup suggère la forme courte (P2)

**Goal**: `Essaie :` propose `bsms send "Test appairage bsms"` quand `phone.number` est réglé.

**Independent Test**: setup complet, `phone.number` réglé, SMS de test refusé : suggestion courte.

- [ ] T008 [US2] Adapter les tests de `setup_test.go` (`TestSetupPhoneNumber`, `TestSetupTestSMS`, `TestSetupNetwork`) : forme courte quand `phone.number` est réglé, forme longue avec le numéro donné par le téléphone non enregistré, exemple fictif sinon
- [ ] T009 [US2] Ajouter `setupReport.numberSet` (data-model.md `setupReport.numberSet`, hors JSON) rempli dans `report` et l'utiliser dans `writeSetupNext` de `setup.go` (research.md R6) ; T008 vert

## Phase 5: Polish

- [ ] T010 [P] Aide de send dans `cli.go` : `Use` `send <destinataire> [texte|-] | send <texte>`, règle dans `Long`, exemple `bsms send "Réunion à 14 h"   # à toi-même (phone.number)`
- [ ] T011 [P] README.md : section `bsms send` (forme courte, règle, ligne `→`, consigne sans `phone.number`) et exemple de fin de setup
- [ ] T012 gofmt, `task lint`, `go test -p 1 -count=1 .`
- [ ] T013 Validation manuelle quickstart.md (par l'utilisateur : envoi réel accepté par lui seul, constitution IV)

## Dependencies & Execution Order

- T001 → T002 → US1 (T003-T007) → US2 (T008-T009) → Polish.
- US2 ne dépend pas d'US1 fonctionnellement (suggestion seule), mais la suggestion n'a de sens qu'une fois la forme courte livrée : même PR.
- T010 et T011 en parallèle.

## Parallel Example

```text
T010 aide de send (cli.go) ∥ T011 README.md
```

## Implementation Strategy

MVP = Phase 1-3 (forme courte utilisable). US2 et Polish dans la même PR, une seule release.
