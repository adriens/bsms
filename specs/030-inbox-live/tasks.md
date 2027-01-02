# Tasks: SMS reçus en direct (`inbox list --follow` et fichier `inbox.file`)

**Input**: Design documents from `specs/030-inbox-live/`

**Tests**: demandés par la constitution (tests automatiques pour chaque comportement).

## Phase 1: Setup

Aucune (paquet existant, aucune dépendance).

## Phase 2: Foundational

- [X] T001 Ajouter l'événement `inbox_file_failed` (data-model.md « Événement inbox_file_failed ») dans journal.go (`eventNames`, `eventKinds`), openapi.json (enum) et le compte de journal_test.go

## Phase 3: User Story 1 — Suivre les SMS reçus en direct (P1) 🎯 MVP

**Goal**: `bsms inbox list --follow` affiche les SMS retenus puis chaque nouveau en < 2 s.

**Independent Test**: insérer un SMS depuis un autre processus/store pendant `--follow` ; il s'affiche une fois.

- [X] T002 [US1] Verrou `<db>.watch.lock` tenu par `inbox fetch --watch` et fonction `watchRunning(db)` (data-model.md « Verrou ») dans inbox_fetch_cli.go
- [X] T003 [US1] Option `--follow` de `inbox list` : refus avec `--until` (code 2), affichage initial ancien → récent, curseur = id max, suivi via `st.follow` sur `sms_received` + `AfterID`, `--json` ligne à ligne, masquage, avertissements de relève (contracts/cli.md) dans inbox_cli.go
- [X] T004 [US1] Tests : affichage initial, nouveau SMS d'un autre store, filtre `--from`, `--json`, aucun marquage lu, `--until` refusé, avertissement sans relève et sans avertissement avec le verrou de watch, dans inbox_cli_test.go

**Checkpoint**: US1 testable seule.

## Phase 4: User Story 2 — Fichier des SMS reçus (P2)

**Goal**: `inbox.file` reçoit une ligne JSON par SMS nouveau.

**Independent Test**: relève de 2 SMS nouveaux + 1 connu → 2 lignes JSON, fichier 0600.

- [X] T005 [US2] Réglage `inbox.file` (data-model.md « Réglage inbox.file ») : validation dans knownSettings et développement de `~` dans setSetting, contacts.go
- [X] T006 [US2] `appendInboxFile` (data-model.md « Ligne du fichier ») : dossier 0700, fichier 0600, `O_APPEND`, un seul write, dans inbox_file.go (nouveau)
- [X] T007 [US2] Appel dans `fetcher.run` pour chaque SMS nouveau ; échec mémorisé (`fetchResult.FileError`), un `inbox_file_failed` par relève ; avertissement stderr dans `fetchOnce` et `fetchWatch`, inbox_fetch.go et inbox_fetch_cli.go
- [X] T008 [P] [US2] Aide et complétion de `config` pour `inbox.file` dans contacts_cli.go ; `inbox.file` dans `bsms about` (texte et JSON) dans about_snapshot.go / about.go
- [X] T009 [US2] Tests : désactivé par défaut, création 0700/0600, pas de doublon, format = `inbox list --json`, chemin relatif refusé, `~` développé, échec → SMS en base + événement unique, troncature suivie, dans inbox_file_test.go (nouveau)

**Checkpoint**: US1 et US2 fonctionnent indépendamment.

## Phase 5: Polish

- [X] T010 [P] README section réception : `--follow`, `inbox.file`, `tail -F | jq`, `jq --unbuffered`, confidentialité 0600 sans masquage, rotation logrotate `copytruncate`, dans README.md
- [X] T011 [P] Mentionner `--follow` et `inbox.file` dans skills/bsms/SKILL.md (doit passer `TestSkillMatchesCLI`)
- [X] T012 `go vet` et `go test` complets (`TMPDIR=~/.cache/b28/tmp`), puis validation manuelle quickstart.md avec `HOME` isolé

## Dependencies & Execution Order

- T001 avant T007.
- US1 (T002–T004) et US2 (T005–T009) indépendantes ; T008 parallèle à T006/T007.
- Polish après les deux histoires.

## Implementation Strategy

MVP = US1 (suivi en direct), puis US2, puis doc et validation ; une seule PR.
