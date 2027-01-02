# Tasks: Fenêtre de déclenchement des SMS rattrapés (`inbox.live_window`)

**Input**: `specs/031-inbox-live-window/` (plan.md, spec.md, research.md, data-model.md, contracts/cli.md)

**Tests**: demandés par la spec (SC-001 à SC-004).

## Phase 1: Setup

- [ ] T001 Vérifier la branche `031-inbox-live-window` et la suite verte de départ (`go vet ./...`)

## Phase 2: Foundational

- [ ] T002 Constante `inboxLiveWindow`, `parseInboxLiveWindow` (data-model.md Réglage.valeur, research R4) et `inboxConfig.LiveWindow` dans inbox.go
- [ ] T003 Validateur `inbox.live_window` dans `knownSettings` de contacts.go

## Phase 3: User Story 1 — Rattrapage silencieux au-delà de la fenêtre (P1) 🎯 MVP

**Independent test**: SMS de 3 j et de 1 h relevés ensemble : un seul `sms_received`, un `inbox_late`.

- [ ] T004 [US1] `saveReceived(…, late)` dans inbox.go : pas de `sms_received` si late ; `insertReceived` l'enveloppe à `late=false` (data-model.md SMS reçu en retard.late)
- [ ] T005 [US1] `meshRoute(…, late)` dans mesh_route.go : après la protection STOP, rien si late (research R2)
- [ ] T006 [US1] fetcher.run dans inbox_fetch.go : calcul de late (research R5), pas de ligne inbox.file, `fetchResult.Late`, événement `inbox_late` en fin de relève (data-model.md Événement inbox_late.count, .cause)
- [ ] T007 [US1] Événement `inbox_late` dans journal.go (catalogue, libellé, niveau), compte dans journal_test.go, enum d'openapi.json
- [ ] T008 [US1] Tests dans inbox_late_test.go : fenêtre défaut, 0, STOP en retard marqué, mesh non transféré, inbox.file, âge négatif

## Phase 4: User Story 2 — Régler la fenêtre (P2)

**Independent test**: `config set inbox.live_window 30m` → code 2 ; `3d` accepté et visible dans `about`.

- [ ] T009 [US2] Aide, exemple et complétion de `config` dans contacts_cli.go ; aide d'`inbox` dans inbox_cli.go
- [ ] T010 [US2] `inboxInfo.LiveWindow` dans about_snapshot.go et rendu dans about_render.go (contracts/cli.md)
- [ ] T011 [US2] Tests dans inbox_late_test.go : valeurs refusées (code 2), acceptées, `about`

## Phase 5: Polish

- [ ] T012 [P] README.md (« Réception des SMS », réglages, catalogue des événements) et skills/bsms/SKILL.md
- [ ] T013 gofmt, go vet, suite complète (`TMPDIR=~/.cache/b28/tmp go test -count=1 .`)

## Dependencies

T002–T003 → US1 (T004 → T005 → T006 → T007 → T008) → US2 (T009–T011) → Polish.
US2 dépend seulement de T002–T003 ; T012 en parallèle de tout le reste.

## Implementation Strategy

MVP = US1 avec le défaut 24h ; US2 rend la fenêtre réglable et visible.
