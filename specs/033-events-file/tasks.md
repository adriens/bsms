# Tasks: Journal d'événements en fichier JSON Lines (`events.file`)

**Input**: `specs/033-events-file/` (plan, spec, research, data-model, contracts/cli.md, quickstart)

**Tests**: demandés (constitution IV et SC-001 : exactement une fois, à vérifier par tests).

## Phase 1: Setup

- [ ] T001 Créer `events_file.go` (constante `eventsFileS = "events.file"`) et `events_file_test.go` vides à la racine

## Phase 2: Foundational

- [ ] T002 Ajouter la migration 15 (table `events_file`, data-model.md `events_file.id`, `.path`, `.seq`, `.error`, `.failed_at`) à la liste `migrations` de `store.go`
- [ ] T003 Ajouter les événements `events_file_failed` et `events_file_missed` (data-model.md « Événements ajoutés ») au catalogue `eventNames`/`eventKinds` de `journal.go`, à `openapi.json` et au compte de `journal_test.go`
- [ ] T004 Valider le réglage `events.file` dans `knownSettings` et `setSetting` de `contacts.go` : chemin développé comme `inbox.file` (data-model.md `Réglage events.file`), refus croisé du même chemin qu'`inbox.file` (code 2, messages de contracts/cli.md)

## Phase 3: User Story 1 - Suivre le journal dans un fichier (P1) 🎯 MVP

**Goal**: chaque événement après activation est ajouté au fichier, une ligne JSON identique à `bsms events --json`.

**Independent Test**: quickstart étapes 1, 2 et 5.

- [ ] T005 [US1] Tests dans `events_file_test.go` : activation sans historique, ligne égale à `events --json`, chemin relatif et même chemin qu'`inbox.file` refusés, désactivation, fichier 0600 et dossier 0700
- [ ] T006 [US1] Activation et désactivation dans `events_file.go`, appelées par `setSetting` (`contacts.go`) : ligne `events_file` créée avec le dernier `seq`, effacée au réglage vide (research R7)
- [ ] T007 [US1] `flushEventsFile` dans `events_file.go` : transaction d'écriture, lecture du curseur, lots de 500 via `eventsAfter`, un seul `write` en `O_APPEND` par lot, curseur avancé, commit (research R1, R2, R4)
- [ ] T008 [US1] Déclencher le vidage après chaque commit qui a produit des événements dans `store.committed` de `journal.go`, sans réentrance (garde dans le store)

**Checkpoint**: US1 utilisable (`tail -F … | jq`).

## Phase 4: User Story 2 - Aucune perte en cas d'incident (P2)

**Goal**: exactement une fois, même après échec, arrêt ou plusieurs processus ; signalement sans faire échouer l'action.

**Independent Test**: quickstart étape 3.

- [ ] T009 [US2] Tests dans `events_file_test.go` : fichier non inscriptible (commande réussie, stderr, un seul `events_file_failed` par série, fichier complété ensuite), dernière ligne au-delà du curseur (pas de doublon), ligne incomplète complétée, événements effacés (`events_file_missed` avec le nombre), deux stores sur la même base
- [ ] T010 [US2] Échec dans `events_file.go` : erreur gardée (`events_file.error`, `failed_at`), `events_file_failed` et message stderr à la première erreur, effacement au retour (research R5)
- [ ] T011 [US2] Relecture de la dernière ligne du fichier avant écriture et recalage du curseur ; `\n` ajouté à une ligne incomplète dans `events_file.go` (research R3)
- [ ] T012 [US2] Écart entre curseur et plus ancien `seq` : `events_file_missed` avec `count` dans `events_file.go` (research R6)
- [ ] T013 [US2] Vidage périodique (30 s) dans `serve.go` s'il reste des événements ou une erreur en cours, et test de rattrapage avec horloge simulée dans `events_file_test.go` (research R8)

## Phase 5: User Story 3 - Rotation et changement de fichier (P3)

**Goal**: rotation externe suivie, changement de chemin sans reprise.

**Independent Test**: quickstart étape 4.

- [ ] T014 [US3] Tests dans `events_file_test.go` : fichier renommé puis nouvel événement dans un nouveau fichier ; changement de chemin → nouveau fichier à partir du changement, ancien intact
- [ ] T015 [US3] Recalage du curseur quand `events_file.path` diffère du réglage dans `events_file.go` (research R7)

## Phase 6: Polish & Cross-Cutting

- [ ] T016 [P] État dans `about_snapshot.go` et `about_render.go` (`journal.file`, `journal.file_error`) et dans `/health` (`api.go`, `events.file`, `events.file_error`), avec tests (contracts/cli.md)
- [ ] T017 [P] Documentation : réglage, format, rotation, échecs dans `README.md` et `skills/bsms/SKILL.md`
- [ ] T018 `gofmt`, `go vet`, suite complète `TMPDIR=~/.cache/b28/tmp go test -count=1 .`, quickstart avec HOME isolé

## Dependencies

- Phase 2 (T002–T004) avant toute histoire.
- US1 (T005–T008) avant US2 et US3 (elles étendent `flushEventsFile`).
- US2 et US3 indépendantes entre elles ; T016 et T017 en parallèle à la fin.

## Parallel Example

- T016 et T017 (fichiers différents).

## Implementation Strategy

MVP = Phases 1–3 (fichier écrit à chaque commit) ; puis US2 (robustesse, cœur de la promesse) ; puis US3 ; livraison en une seule PR (closes #177).
