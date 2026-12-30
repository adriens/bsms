---

description: "Task list for feature 002-sms-queue"
---

# Tasks: File d'attente de SMS avec TTL et priorité

**Input**: Design documents from `specs/002-sms-queue/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/, quickstart.md

**Tests**: inclus — la constitution (IV) exige une logique testable sans Bluetooth, et
quickstart.md §1 liste les scénarios automatiques. Tous les tests utilisent une base
`t.TempDir()` et le faux téléphone de cli_test.go ; numéros fictifs `+687000xxx` uniquement.

## Format: `[ID] [P?] [Story] Description`

- **[P]** : parallélisable (fichiers différents, pas de dépendance sur une tâche inachevée)
- **[Story]** : user story de spec.md (US1…US5)

---

## Phase 1: Setup (Shared Infrastructure)

- [X] T001 Ajouter `modernc.org/sqlite@v1.64.0` puis `go mod tidy` dans go.mod / go.sum ; vérifier `CGO_ENABLED=0 go build ./...` (research.md R1)

---

## Phase 2: Foundational (Blocking Prerequisites)

**⚠️ CRITICAL** : aucune user story ne peut commencer avant la fin de cette phase.

- [X] T002 Créer store.go : `type store struct{ db *sql.DB; now func() time.Time; retention time.Duration }` ; `openStore(path string, now func() time.Time, retention time.Duration) (*store, error)` : chemin par défaut `os.UserConfigDir()/bsms/bsms.db` sauf `BSMS_DB` (résolu par l'appelant), `MkdirAll` + `Chmod 0700` du dossier, fichiers base/`-wal`/`-shm` en `0600` (umask `077` au moment de la création, puis `Chmod`), pragmas `journal_mode=WAL`, `busy_timeout=5000`, `synchronous=FULL`, `foreign_keys=ON` ; erreurs explicites en français (« base de la file illisible : … ») (research.md R1 ; FR-013)
- [X] T003 Dans store.go, migrations versionnées : table `schema_version` (data-model.md schema_version.version), slice ordonnée de migrations SQL appliquées dans une transaction ; migration 1 : tables `queue` (data-model.md queue.name, queue.created_at, insertion de `default`) et `sms` avec contraintes et index de data-model.md (data-model.md sms.id, sms.queue, sms.number, sms.text, sms.encoding, sms.segments, sms.priority, sms.state, sms.enqueued_at, sms.deadline, sms.attempts, sms.last_error, sms.device, sms.finished_at, sms.replay_of, sms.replayed_as ; `ON DELETE SET NULL` sur les liens de rejeu) (research.md R11 ; FR-016)
- [X] T004 Dans store.go, type `queuedSMS` (champs et tags JSON de contracts/json-output.md « Objet SMS », instants formatés RFC 3339 en heure locale, champs nullables en pointeurs), constantes de priorité `low`/`high`/`urgent` ↔ 0/1/2 (data-model.md sms.priority) et d'états avec libellés français (data-model.md sms.state « Libellés affichés »), helpers de scan d'une ligne
- [X] T005 [P] Créer lock.go : `transferLockDir()` → `os.UserConfigDir()/bsms` (jamais `$XDG_RUNTIME_DIR`, absente sous cron), créé en `0700`, **indépendant de `BSMS_DB`** ; `acquireTransferLock(ctx, dir string) (release func(), err error)` : `os.OpenFile(dir/transfer.lock, O_CREATE|O_RDWR, 0600)`, `syscall.Flock(LOCK_EX|LOCK_NB)` réessayé toutes les 200 ms jusqu'à `ctx.Done()` (erreur « un autre transfert Bluetooth est en cours »), libération par `LOCK_UN` + `Close` (research.md R3 ; FR-010)
- [X] T006 [P] Créer lock_test.go : deux acquisitions dans le même test (descripteurs distincts) → la seconde attend puis réussit après libération ; contexte expiré → erreur ; fichier créé en `0600`
- [X] T007 Dans output.go, erreur sentinelle `errPending` (« SMS encore en attente : téléphone injoignable ») → code 4 dans `exitCode` ; ne pas changer 0–3 (research.md R8 ; FR-014)
- [X] T008 Modifier cli.go / main.go : `newRootCmd` reçoit en plus `openStore func() (*store, error)` et le dossier du verrou de transfert (main : `transferLockDir()` ; tests : `t.TempDir()` partagé) ; `openStore` (main) résout `BSMS_DB`, `BSMS_RETENTION` via `parseRetention` (dans queue.go : durée Go ou `Nd`, défaut 30 j ; invalide → `usageError` renvoyée à l'ouverture, donc code 2 sur la commande qui ouvre la base) et `time.Now` ; la base n'est ouverte que par les commandes qui en ont besoin ; `fang.WithNotifySignal(os.Interrupt, syscall.SIGTERM)` ; aide racine : codes « 0 succès, 1 échec, 2 usage, 3 résultat inconnu, 4 SMS encore en attente » et variables `BSMS_DB`, `BSMS_RETENTION` (research.md R6, R9)
- [X] T009 Dans cli_test.go, étendre le helper `runCLI` : base temporaire par test (`t.TempDir()`), horloge contrôlable, faux téléphone pouvant compter les sessions ouvertes simultanément et enregistrer l'ordre des `Send` ; créer store_test.go : ouverture → droits `0700`/`0600`, migration idempotente (2 ouvertures), file `default` présente

**Checkpoint** : base ouverte et migrée, verrou de transfert, code 4 disponibles.

---

## Phase 3: User Story 1 - Mettre un SMS en file et le délivrer plus tard (Priority: P1) 🎯 MVP

**Goal** : `send --queue` enregistre sans Bluetooth ; `queue poll` délivre ; rien n'est perdu.

**Independent Test** : téléphone simulé injoignable, `send --queue` (< 1 s, identifiant) ;
`queue poll` → code 4, SMS en attente ; téléphone joignable, `queue poll` → envoyé, code 0.

### Tests for User Story 1

- [X] T010 [P] [US1] Dans store_test.go : `enqueue` → `pending`, échéance = maintenant + 24 h, `queue = default` ; `claimNext` renvoie le plus ancien et le passe `sending` ; `finish` vers `sent`/`rejected`/`unknown` renseigne `finished_at` et `device` ; `recoverOrphans` passe un `sending` à `unknown` (data-model.md sms.state, sms.finished_at, sms.device) ; durabilité (SC-001) : 100 `enqueue`, abandon du `*sql.DB` sans `Close` ni checkpoint WAL, réouverture → 100 SMS `pending` intacts
- [X] T011 [P] [US1] Dans queue_test.go (nouveau) : passe avec téléphone joignable → tous envoyés, une seule session `Open` ; `Open` en échec → seul le SMS en tête a `attempts=1` et `last_error`, les autres intacts, résultat « en attente » ; `errRefused` → `rejected` ; `errUnknown` ou autre erreur de `Send` → `unknown` ; aucun SMS `unknown`/`rejected` relancé par une seconde passe (SC-007) ; 3 passes concurrentes (goroutines, même base, même dossier de verrou) sur 100 SMS → 100 `sent`, 0 doublon, jamais 2 sessions ouvertes en même temps (SC-004)
- [X] T012 [P] [US1] Dans cli_test.go : `send --queue` → aucun `Devices`/`Open`, réponse en moins d'une seconde (SC-005), sortie « en file #1 (file default, priorité low) pour +687000001, échéance … », JSON `{"queued":true,"sms":…}` ; numéro/texte invalide ou > 3 SMS → code 2, rien en base ; `--queue --dry-run` → code 2 ; `queue poll` codes 0 / 4 / 1 (rejeté) / 3 (inconnu) et bilan humain/JSON conformes à contracts/ ; `send` immédiat pendant qu'un autre détenteur tient le verrou → attend, puis échoue à l'expiration de `--timeout` ; deux runs avec des `BSMS_DB` différents mais le même dossier de verrou → jamais 2 sessions simultanées

### Implementation for User Story 1

- [X] T013 [US1] Dans store.go, `enqueue(number, text, encoding string, segments, priority int, deadline time.Time) (queuedSMS, error)` (data-model.md sms.number, sms.text, sms.encoding, sms.segments, sms.priority, sms.enqueued_at, sms.deadline ; état initial `pending`)
- [X] T014 [US1] Dans store.go, `expireDue()`, `recoverOrphans()`, `claimNext()` en transaction `BEGIN IMMEDIATE` (filtre `queue = ?`, `default` pour l'instant ; ordre `priority DESC, enqueued_at, id`, échéance future), `recordConnectFailure(id, cause)` (data-model.md sms.attempts, sms.last_error — cause sans numéro ni texte), `finish(id, state, device, cause)` ; `purge()` des finals plus vieux que `retention`, appelée à l'ouverture (research.md R4 ; data-model.md « Purge » ; FR-017)
- [X] T015 [US1] Créer queue.go : `runPass(ctx, st *store, p phone, pick func(ctx) (string, error), lockDir string, step time.Duration, log func(event)) (passSummary, error)` : prend le verrou de transfert (`lockDir` = dossier du verrou, pas celui de la base), `recoverOrphans`, `expireDue`, s'il y a des `pending` choisit le téléphone et ouvre **une** session (délai `step`), puis boucle `claimNext` → `Send` (délai `step` par SMS) → `finish`, en relisant l'ordre avant chaque SMS ; échec d'ouverture → `recordConnectFailure` sur le SMS en tête et arrêt ; `passSummary` (sent, rejected, unknown, expired, pending) et `summary.err()` selon research.md R8 (`errUnknown` → 3, rejeté → 1, `errPending` → 4) (research.md R5 ; FR-007, FR-008)
- [X] T016 [US1] Dans cli.go, `send --queue` : mêmes validations que `send` (réutiliser la séquence readText/normalize/smsSegments, avertissement multi-SMS), puis `enqueue` avec échéance par défaut 24 h, sans accès au téléphone ; sortie humaine/JSON selon contracts/cli.md et contracts/json-output.md « send --queue » ; `--queue` + `--dry-run` → usageError (FR-002, FR-003 ; SC-005)
- [X] T017 [US1] Dans cli.go, `send` immédiat : prendre `acquireTransferLock` (dossier du verrou injecté, indépendant de la base) avant `Open`, borné par `--timeout`, sans ouvrir la base (FR-010)
- [X] T018 [US1] Créer queue_cli.go : commande `queue` (sans sous-commande → aide + code 2) et `queue poll` : ouvre la base, `runPass` avec `step = --timeout` et un contexte **sans** délai global (adapter `PersistentPreRunE` de cli.go pour ne pas appliquer `--timeout` aux commandes `queue poll`), bilan « file default : N envoyés, … » ou JSON « queue poll (passe) » ; étapes `--verbose` avec l'identifiant `#id` seulement, **jamais le numéro ni le texte** (constitution II) (contracts/cli.md « queue poll »)

**Checkpoint** : MVP — mise en file et délivrance différée fonctionnelles et testées.

---

## Phase 4: User Story 2 - Faire expirer les SMS trop vieux (TTL) (Priority: P1)

**Goal** : `--ttl` à la mise en file ; un SMS échu n'est jamais poussé.

**Independent Test** : `send --queue --ttl 1ms`, attendre, `queue poll` → `expired`, aucun `Send`.

- [X] T019 [P] [US2] Dans queue_test.go / cli_test.go : `parseTTL` (`30m`, `2h`, `3d`, RFC 3339 future → échéance ; `0`, négatif, date passée, texte invalide → usageError) ; horloge avancée au-delà de l'échéance → passe : `expired`, `finished_at` renseigné, aucun `Send`, code 0 si rien d'autre (SC-002) ; `--ttl` sans `--queue` → code 2
- [X] T020 [US2] Dans queue.go, `parseTTL(s string, now time.Time) (time.Time, error)` : durée Go, `Nd`, ou RFC 3339 ; résultat strictement futur, stocké en UTC (research.md R10 ; data-model.md sms.deadline ; FR-004)
- [X] T021 [US2] Dans cli.go, option `--ttl` de `send` (usageError sans `--queue`) transmise à `enqueue` ; échéance affichée en heure locale dans la sortie (FR-004, FR-005)

**Checkpoint** : US1 + US2 = valeur P1 complète.

---

## Phase 5: User Story 3 - Prioriser les SMS urgents (Priority: P2)

**Goal** : priorités `low`/`high`/`urgent`, `urgent` absolu, ordre relu avant chaque SMS,
changement de priorité, rappel à la mise en file d'un `urgent`.

**Independent Test** : A `low`, B `high`, C `urgent` → ordre d'envoi C, B, A.

- [X] T022 [P] [US3] Dans queue_test.go / cli_test.go : ordre C, B, A puis FIFO à priorité égale (SC-003) ; un `urgent` inséré depuis le faux `Send` du 1er SMS part en 2e position ; `queue priority 3 urgent` → rang modifié, même id ; sur un SMS terminé ou `sending` → code 1 ; niveau invalide → code 2 ; `send --queue --priority urgent` → rappel sur stderr (absent en `--json`) ; `--priority` sans `--queue` → code 2
- [X] T023 [US3] Dans queue.go, `parsePriority(s string) (int, error)` (data-model.md sms.priority) et, dans store.go, `setPriority(id, priority) (queuedSMS, error)` refusé hors `pending` (FR-012)
- [X] T024 [US3] Dans cli.go, option `--priority` de `send --queue` et rappel `urgent` sur stderr (texte de contracts/cli.md « send --queue », hors `--json`) (FR-002, FR-006)
- [X] T025 [US3] Dans queue_cli.go, `queue priority <id> <niveau>` : id `12` ou `#12` (non entier → code 2) ; sortie « #12 : priorité low → urgent » ou JSON (contracts/cli.md « queue priority »)

---

## Phase 6: User Story 4 - Consulter et gérer la file (Priority: P3)

**Goal** : lister, historique, annuler, DLQ et rejeu.

**Independent Test** : deux SMS en file, en annuler un → un en attente, un « annulé » dans
l'historique ; un SMS `unknown` apparaît dans la DLQ et son rejeu crée un nouveau SMS lié.

- [X] T026 [P] [US4] Dans store_test.go / cli_test.go : `queue list` dans l'ordre d'envoi, file vide → « file default : vide » ; `history` tri, `--state`, `--limit` ; `cancel` (pending → cancelled ; terminé/en cours/inexistant → code 1) ; `dlq` : une ligne par SMS, totaux par état, `--state`, JSON avec `totals` ; `replay` d'un `unknown` → nouveau `pending` (même numéro/texte, priorité d'origine, échéance depuis maintenant, `replay_of`), origine avec `replayed_as` ; `replay --priority urgent --ttl 1h` ; replay d'un `sent`/`pending` → code 1 ; purge (`retention` 1 ns) → finals supprimés, `pending` conservés, liens de rejeu mis à NULL ; `--json` valide pour chaque commande
- [X] T027 [US4] Dans store.go, `listPending()`, `history(state string, limit int)`, `dlq(state string, limit int)` + totaux (toutes filtrées sur `queue = 'default'`), `cancel(id)`, `replay(id, priority *int, deadline time.Time)` en transaction (data-model.md sms.replay_of, sms.replayed_as, sms.finished_at ; « Vues dérivées », « Rejeu » ; FR-011, FR-012, FR-018, FR-019)
- [X] T028 [US4] Dans output.go, rendus humains de la file : ligne SMS (id, priorité, numéro, aperçu du texte tronqué à 20 caractères, échéance/état, tentatives, cause, `→ rejoué #N`) stylés sur terminal seulement, et ligne de totaux DLQ (contracts/cli.md « queue list », « queue history », « queue dlq »)
- [X] T029 [US4] Dans queue_cli.go, `queue list`, `queue history [--state] [--limit]`, `queue dlq [--state] [--limit]`, `queue cancel <id>`, `queue replay <id> [--priority] [--ttl]` (rappel `urgent` comme `send --queue`) ; états hors de la liste autorisée → code 2 (contracts/cli.md, contracts/json-output.md)

---

## Phase 7: User Story 5 - Délivrer en continu (Priority: P3)

**Goal** : `queue poll --watch` envoie dès que possible, relance plafonnée à 30 s, journal par
événement.

**Independent Test** : `--watch` avec téléphone simulé injoignable ; mise en file depuis un
autre store sur la même base ; téléphone rendu joignable → SMS envoyé sans autre action.

- [X] T030 [P] [US5] Dans queue_test.go : `watch` avec horloge/attentes injectées : délais 1 s, 2 s, 4 s… plafonnés à 30 s, remis à 1 s après succès ou nouvelle mise en file ; SMS envoyé après retour du téléphone ; annulation du contexte hors transfert → retour nil ; pendant un `Send` bloqué → SMS `unknown` ; en `--json`, chaque ligne émise est un JSON valide sans numéro ni texte (contracts/json-output.md « queue poll --watch »)
- [X] T031 [US5] Dans queue.go, `watch(ctx, …, sleep func(ctx, d) error, log func(event))` : boucle de passes, sondage 2 s quand la file est vide, nouvelle mise en file détectée par changement de `MAX(id)` entre deux sondages, relance exponentielle plafonnée à 30 s quand le téléphone est injoignable, événements `started`, `sent`, `rejected`, `unknown`, `expired`, `connect_failed` (avec `retry_in`), `phone_back`, `stopped` (research.md R6, R7 ; FR-009)
- [X] T032 [US5] Dans queue_cli.go et output.go, option `--watch` : journal humain horodaté sur stderr (`2026-12-31T09:30:00+11:00  envoyé  #12  urgent`, couleurs sur terminal seulement) ou JSON Lines sur stdout en `--json` ; code 0 à l'arrêt demandé, 1 sur erreur de base (contracts/cli.md « queue poll »)

---

## Phase 8: Polish & Cross-Cutting Concerns

- [X] T033 [P] Mettre à jour README.md : file d'attente (`send --queue`, `--priority`, `--ttl`), commandes `queue …`, DLQ et rejeu, priorité absolue d'`urgent` et rappel de lancer le traitement, un seul transfert à la fois (un `send` immédiat lancé pendant une passe attend, dans la limite de `--timeout`), variables `BSMS_DB`/`BSMS_RETENTION`, emplacement et droits de la base, code de sortie 4, exemple de service systemd **utilisateur** pour `bsms queue poll --watch` (`Restart=on-failure`, `Environment=BSMS_DEVICE=…`) — numéros et adresses fictifs uniquement
- [X] T034 [P] Champ `Example:` (affiché par Fang) pour chaque nouvelle commande, numéros fictifs `+687000xxx` : `send` (ajouter `bsms send --queue --priority urgent --ttl 2h +687000001 "Alerte"` et `echo ok | bsms send --queue +687000001`), `queue` (vue d'ensemble), `queue list`, `queue history --state sent --limit 5`, `queue dlq --state unknown`, `queue poll`, `queue poll --watch --json`, `queue cancel 12`, `queue priority 12 urgent`, `queue replay 12 --ttl 1h` dans cli.go / queue_cli.go ; test dans cli_test.go : `--help` de chaque commande contient sa section d'exemples
- [X] T035 Vérifier les journaux et messages d'erreur : aucun numéro ni texte de SMS dans les événements `--watch`, les étapes `--verbose` des commandes `queue` ni dans `last_error` (relecture de queue.go/store.go + assertion dans queue_test.go sur la sortie de T030) (constitution II)
- [X] T036 Lancer `task` (lint, test, build) et `task release:snapshot` (binaire statique avec SQLite, 3 archives)
- [X] T037 Dérouler specs/002-sms-queue/quickstart.md §2 (sans téléphone, base jetable) ; §3 seulement avec l'accord explicite de l'utilisateur et un numéro qu'il fournit, jamais écrit dans le dépôt

---

## Dependencies & Execution Order

- **Setup (T001)** → **Foundational (T002–T009)** → user stories.
- **US1 (T010–T018)** : base de toutes les autres stories (enqueue, passe, `queue`).
- **US2 (T019–T021)** : après US1 (option de `send --queue`, passe).
- **US3 (T022–T025)** : après US1 ; indépendante de US2.
- **US4 (T026–T029)** : après US1 ; `replay` réutilise `parseTTL` (US2) et `parsePriority` (US3).
- **US5 (T030–T032)** : après US1 (réutilise `runPass`).
- **Polish (T033–T037)** : après les stories retenues.
- Dans chaque story : tests d'abord (doivent échouer), puis store → queue → CLI.
- Fichiers partagés (store.go, cli.go, queue_cli.go, output.go) : tâches séquentielles.

## Parallel Example

```text
Phase 2 : T005 (lock.go) ‖ T006 (lock_test.go) ‖ T002→T003→T004 (store.go)
US1     : T010 (store_test.go) ‖ T011 (queue_test.go) ‖ T012 (cli_test.go)
Après US1 : US2, US3 et US5 peuvent avancer en parallèle (fichiers de test distincts,
            implémentations sérialisées sur cli.go / queue.go)
```

## Implementation Strategy

1. **MVP** : Phases 1–3 (US1) → mise en file + passe, testable et utilisable via cron.
2. **P1 complet** : + US2 (TTL).
3. **P2** : + US3 (priorités, rappel `urgent`).
4. **P3** : + US4 (consultation, DLQ, rejeu) puis US5 (continu, journaux).
5. Polish : README, contrôle confidentialité, `task`, quickstart ; commits sémantiques
   (`feat(queue): …`, `test(queue): …`, `docs(readme): …`).
