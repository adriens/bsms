# Tasks: Journal d'événements (consigner d'abord, diffuser ensuite)

**Input**: Design documents from `specs/015-event-journal/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/cli.md, contracts/api.md,
contracts/console-web.md, quickstart.md

**Tests**: demandés (principe IV ; SC-001 à SC-007 vérifiés automatiquement) ; bases temporaires,
horloge simulée, `fakePhone`/`simPhone`, `httptest`, données fictives uniquement (+6870000xx),
jamais de vrai téléphone ni de Bluetooth.

## Format: `[ID] [P?] [Story] Description`

---

## Phase 1: Setup

- [X] T001 Vérifier la base de départ : `task lint test` au vert sur la branche `015-event-journal`

---

## Phase 2: Foundational (bloquant)

**Purpose**: table, catalogue, écriture atomique et lecture du journal, dont dépendent toutes les
histoires.

- [X] T002 [P] journal.go : catalogue `eventKinds` (nom → libellé, niveau `info|warn|error`, icône) pour les 22 noms de data-model.md « Catalogue eventKinds », niveaux existants repris (research.md R11) ; fonctions `eventLabel`, `eventLevel`, `eventSymbol` ; test dans journal_test.go : chaque libellé ≤ 20 caractères, chaque niveau valide
- [X] T003 queue.go : struct `event` complétée avec `Seq` (`seq`), `Source` (`source`), `Level` (`level`), `Ref` (`ref,omitempty`), `Events` (`events,omitempty`) en gardant les champs JSON existants (research.md R12 ; data-model.md `Événement.Seq`, `Événement.Source`, `Événement.Level`, `Événement.Ref`, `Événement.Events`) ; `Seq`, `Source`, `Level` omis si vides pour ne pas changer les sorties avant branchement
- [X] T004 store.go : migration 6 : table `event`, index `event_at`, `event_sms`, `event_ref`, `event_inbox` et reprise SQL des issues des SMS terminés (origine `backfill`, date `finished_at`, cause `last_error` sauf `sent`, ordre `finished_at, id`) (data-model.md « Migration 6 » ; `Événement.Seq` en `AUTOINCREMENT`, `Événement.Source`, `Événement.Level`, `Événement.Priority`, `Événement.Cause` avec leurs `CHECK` ; research.md R9) ; la reprise est une fonction SQL réutilisable `backfillEvents(tx)` ; tests dans store_test.go : base en version 5 migrée sans perte avec une issue par SMS terminé, rouvrir → pas de doublon
- [X] T005 store.go : champ `source` du store (défaut `cli`) et `st.with(src)` qui rend une copie partageant connexion et cloche (research.md R5 ; data-model.md `Événement.Source`) ; interface `querier` (`*sql.DB` et `*sql.Tx`) et `st.queryOn(q, …)` pour exécuter `UPDATE … RETURNING` dans une transaction
- [X] T006 journal.go : `journalBell` (canal tamponné de 1, envoi non bloquant, partagé par `with`) ; `st.change(fn func(tx *sql.Tx, rec func(event)) error) ([]event, error)` : `rec` complète `Time`, `Source`, `Queue`, `Level` (toujours depuis le catalogue, data-model.md `Événement.Level`), passe `Cause` par `scrubNumbers` et la tronque à 200 caractères (data-model.md `Événement.Cause`, research.md R13), range `ID` dans `sms_id` ou `inbox_id` selon le nom (data-model.md `Événement.ID`), insère avec `RETURNING seq` ; au commit renvoie les événements avec leur `Seq` et sonne la cloche ; `st.record(e)` pour un événement seul (research.md R2, R3)
- [X] T007 journal.go : lecture : `st.events(f eventFilter)` (since, until, sms — correspond à `sms_id` ou `ref` —, received, niveau minimal, noms, origines, limit ; plus récents d'abord) et `st.eventsAfter(after, limit, f)` dans une seule transaction de lecture, renvoyant `events`, `lastSeq` (dernier examiné, même filtré), `more`, `missed` (`after < min(seq) - 1`) ; `st.lastSeq()` (research.md R7 ; data-model.md « Curseur de lecture »)
- [X] T008 journal_test.go : tests de la fondation : `change` qui échoue → ni ligne métier ni événement ; `seq` croissant ; table vidée → `seq` suivant > dernier (`AUTOINCREMENT`) ; cause avec un numéro fictif nettoyée et tronquée ; filtres de `events` ; `eventsAfter` : pages sans trou ni doublon, `lastSeq` qui avance sur des événements filtrés, `missed`

**Checkpoint**: `task lint test` au vert ; le journal s'écrit et se lit en test, rien n'est encore branché.

---

## Phase 3: User Story 1 - Tout ce qui arrive est consigné, quelle que soit son origine (Priority: P1) 🎯 MVP

**Goal**: chaque changement d'état et son événement dans la même transaction, avec la bonne origine.

**Independent Test**: `bsms send`, `bsms queue cancel`, `bsms inbox fetch` (téléphone simulé) puis
lecture de la table : trois faits, dans l'ordre, origine `cli` ; rien ne disparaît après réouverture.

- [X] T009 [US1] store.go : `insertSMS` consigne `enqueued` par SMS (id, priorité, état) dans la transaction de `enqueueAll` et `enqueueMessage` (FR-005a) ; `finish` consigne `sent`/`rejected`/`unknown` ; `expireDue`, `recoverOrphans`, `cancelOptedOut` consignent `expired`/`unknown`/`cancelled` par SMS ; toutes via `st.change` et `queryOn(tx)` ; les méthodes renvoient les événements consignés avec les SMS
- [X] T010 [US1] store.go : `cancel`, `setPriority` (`priority_changed`), `replay` (`replayed` id original + `ref` nouveau, data-model.md `Événement.Ref`, puis `enqueued` du nouveau), `cancelMessage` (`cancelled` par SMS annulé), `deleteSMS` (`deleted` par SMS, état avant effacement), `purgeQueue` (`queue_purged`, count) via `st.change`
- [X] T011 [US1] store.go : `recordConnectFailure` et l'événement `connect_failed` (id, cause, `retry_in`) dans la même transaction ; queue.go : `pass.run`/`watch` utilisent les événements rendus par le store au lieu de les fabriquer (`st.event` supprimé) et `st.record` pour `started`, `stopped`, `phone_back` ; le délai `retry_in` est calculé avant la consignation
- [X] T012 [P] [US1] inbox.go et inbox_fetch.go : `insertReceived` consigne `sms_received` (id reçu) ; `applyStop` consigne `opt_out_applied` seulement si un contact change ; `pruneInbox` consigne `inbox_pruned` et `purgeReceived` `inbox_purged` (count, si > 0) ; `inbox_fetched`, `inbox_failed`, `inbox_unread_restored` via `st.record` ; le `fetcher.emit` ne fabrique plus d'événements
- [X] T013 [US1] origines : cli.go `withStore` en `cli` ; serve.go `st.with("serve")` pour la boucle et la relève, `st.with("api")` pour `apiServer` ; tui.go `st.with("console")` ; demo_traffic.go et le `demoInbound` en `st.with("demo")` ; demo.go : `backfillEvents` après `seedDemoHistory` d'une base neuve (data-model.md `Événement.Source`)
- [X] T014 [US1] journal_test.go : SC-001 : pour chaque action (envoi, envoi à un groupe de 3, annulation, priorité, rejeu, effacement, purge, relève, purge des reçus, désinscription, connexion impossible) et chaque origine (cli, api, console, serve, demo), exactement les événements attendus avec la bonne origine ; FR-002 : erreur injectée (trigger SQL `RAISE` sur `event`) → le changement d'état est annulé aussi, et inversement
- [X] T015 [US1] journal_test.go : SC-004 : base remplie de numéros +6870000xx, alias, groupes, textes marqués et adresses Bluetooth fictives ; après toutes les actions de T014, aucune de ces chaînes dans aucune colonne de `event`

**Checkpoint**: tout est consigné ; l'affichage existant marche encore (événements rendus par le store).

---

## Phase 4: User Story 2 - Une seule diffusion, depuis le journal (Priority: P1)

**Goal**: journal de `serve`, fil web et affichage en direct alimentés par le journal, y compris
les événements des autres processus, en moins de 2 s, une seule fois.

**Independent Test**: `serve` lancé ; un autre processus annule un SMS : la ligne « annulé #12 (cli) »
apparaît dans le journal de `serve` et sur le fil web en < 2 s ; après redémarrage, le fil montre
encore les derniers événements.

- [X] T016 [US2] journal_watch.go : `journalWatcher` : inotify (`golang.org/x/sys/unix`) sur le dossier de la base, masques `IN_MODIFY|IN_CREATE|IN_MOVED_TO|IN_CLOSE_WRITE`, noms `<base>` et `<base>-wal` seuls, rafales regroupées en un réveil ; repli sans inotify ; arrêt propre sur ctx (research.md R4) ; go.mod : `golang.org/x/sys` en dépendance directe (`go mod tidy`)
- [X] T017 [US2] journal_watch.go : `journalFollower{cursor}` : `next(ctx)` attend la cloche du processus, le watcher ou 1 s, puis lit `seq > cursor` par pages de 500 et avance le curseur ; ne bloque jamais un écrivain (FR-010) (data-model.md « Curseur de lecture »)
- [X] T018 [US2] journal_watch_test.go : réveil par la cloche (< 50 ms) ; réveil inotify par un **autre processus** (le binaire de test relancé en sous-processus écrit dans la base) en < 2 s, y compris après `wal_checkpoint(TRUNCATE)` ; filet d'1 s avec le watcher désactivé ; aucun doublon ni trou sur 1 000 événements écrits par deux processus (SC-002, SC-003)
- [X] T019 [P] [US2] logs.go, live.go, queue_cli.go, web.go : `eventLabels`, `eventLevels`, `eventSymbols` remplacés par le catalogue ; la ligne de log texte ajoute `(origine)` quand elle n'est pas `serve` (contracts/cli.md) ; `--json` ajoute `seq`, `source`, `level` (research.md R12)
- [X] T020 [US2] serve.go : le journal de `serve` (texte, logfmt, `--json`) est écrit uniquement par un `journalFollower` parti de `st.lastSeq()` au démarrage (FR-007, FR-008) ; `ps.log` et la relève ne l'écrivent plus directement ; le follower s'arrête après le dernier événement (`stopped`) avant la sortie de `serve`
- [X] T021 [US2] web.go et events.go : le fil lit les 50 derniers événements de la table à chaque rendu ; origine ajoutée en petit quand elle n'est pas `serve` (contracts/console-web.md) ; `eventRing`, `seedEvents`, `recentFinished` et `apiServer.events` supprimés ; tests web_test.go adaptés (fil après redémarrage, sans doublon)
- [X] T022 [US2] queue_cli.go, live.go : l'affichage en direct de `send` et `queue poll` reçoit les événements rendus par les commits de son processus (déjà consignés), dans l'ordre (FR-009) ; tests live_test.go inchangés au libellé près
- [X] T023 [US2] serve_test.go : `serve` en test + écriture par un second `store` (autre connexion) : l'annulation apparaît une fois dans le journal de `serve` (texte et `--json`) en < 2 s ; événements antérieurs au démarrage non réécrits ; fil web rempli après redémarrage (US2 scénarios 1–4)

**Checkpoint**: diffusion homogène ; US1 + US2 = MVP livrable.

---

## Phase 5: User Story 3 - Consulter et suivre le journal (Priority: P2)

**Goal**: `bsms events`, `--follow`, `GET /events?after=` et onglet 7 de la console.

**Independent Test**: `bsms events --sms 42` retrace mise en file → issue ; `--follow` et l'onglet 7
montrent un nouvel événement en < 2 s ; `GET /events?after=n` renvoie exactement la suite.

- [X] T024 [US3] events_cli.go : `bsms events` avec `--since` (durée ou date, comme `inbox list`), `--until`, `--sms`, `--received`, `--level`, `--name` (répétable, validé contre le catalogue), `--source` (répétable, data-model.md `Événement.Source`), `--limit` (défaut 50), `--json` ; sortie texte de contracts/cli.md ; « aucun événement » ; codes 0/1/2 ; enregistrée dans cli.go ; aide générée depuis le catalogue
- [X] T025 [US3] events_cli.go : `--follow` : les `--limit` plus récents en ordre croissant puis `journalFollower` ; JSON Lines avec `--json` ; `--until` refusé (code 2) ; Ctrl-C → code 0
- [X] T026 [P] [US3] events_cli_test.go : filtres, ordre, `--json`, `--sms` qui suit un rejeu (`ref`, SC-006), erreurs d'usage, `--follow` qui affiche un événement écrit par un autre `store` puis s'arrête sur annulation du contexte
- [X] T027 [US3] api.go : `GET /events` (paramètres et réponse de contracts/api.md : `after`, `limit` 1–1000 défaut 100, filtres, `last_seq`, `more`, `missed`, `simulation` en démo) ; 400 en français ; `/health` + `events.last_seq`
- [X] T028 [P] [US3] openapi.json : chemin `/events`, schémas `Event` et `EventPage`, noms d'événements et niveaux (FR-015) ; `/health` complété
- [X] T029 [US3] api_test.go : authentification ; pagination pendant des écritures concurrentes sans trou ni doublon (SC-003) ; `missed` après conservation ; filtres ; 400 ; `simulation` en démo
- [X] T030 [US3] tui_events.go, tui.go, tui_view.go : onglet 7 « journal » (touche `7`, `:events`, `:journal`), 200 derniers, plus récents en tête, filtre `/`, `Entrée` ouvre le SMS dans file/historique/DLQ selon son état ou dans « Reçus », « #id n'existe plus » sinon ; aide `?` ; rafraîchi par `tuiTick` (contracts/console-web.md, research.md R10)
- [X] T031 [US3] tui_test.go : onglet 7 affiché, filtre, `Entrée` vers le bon onglet, événement d'un autre `store` visible après un tick, action de la console consignée en origine `console`

**Checkpoint**: le journal se consulte et se suit partout.

---

## Phase 6: User Story 4 - Conservation et entretien automatique (Priority: P3)

**Goal**: le journal et l'historique sont nettoyés régulièrement, avec une trace.

**Independent Test**: conservation courte + horloge avancée : `serve` efface SMS terminés et vieux
événements sans redémarrer, et consigne `history_pruned` avec les nombres.

- [X] T032 [US4] journal.go et store.go : `st.cleanup()` remplace `purge()` : dans une transaction, SMS terminés au-delà de `retention`, événements par préfixe (`seq <= max(seq) des événements plus vieux que la limite`, research.md R8), messages API orphelins, puis `history_pruned` (data-model.md `Événement.Count` = SMS, `Événement.Events` = événements) seulement si > 0 ; `pruneInbox` garde sa propre conservation ; appelé à l'ouverture de la base
- [X] T033 [US4] serve.go : nettoyage toutes les heures (`cleanupEvery`, horloge injectable) en origine `serve`, sans bloquer la passe d'envoi
- [X] T034 [US4] journal_test.go et serve_test.go : effacement par préfixe même si l'horloge a reculé (pas de trou) ; rien effacé → aucun événement ; SC-007 : 3 jours simulés avec une conservation d'un jour → rien de plus vieux qu'un jour plus un cycle

**Checkpoint**: toutes les histoires fonctionnent indépendamment.

---

## Phase 7: Polish & Cross-Cutting Concerns

- [X] T035 [P] README.md : section « Journal d'événements » (principe consigner puis diffuser, `bsms events`, `--follow`, `GET /events` et curseur, onglet 7, conservation) ; mention dans les sections serve, API et console
- [X] T036 [P] store_test.go ou queue_test.go : benchmark d'une passe de 200 SMS avec `simPhone` avec et sans consignation (table absente simulée) : écart ≤ 5 % (SC-005), résultat noté dans research.md
- [X] T037 Revue des journaux et sorties : aucune donnée personnelle (principe II), libellés français, aide `bsms events --help` et `bsms --help` à jour
- [X] T038 Validation : `gofmt -l .` vide, `go vet ./...`, `go test ./...`, `go test -race ./...`, `CGO_ENABLED=0 go build` ; scénarios 2 à 5 de quickstart.md sur la démo dans un HOME temporaire ; tâches cochées

---

## Dependencies & Execution Order

- **Setup (T001)** → **Foundational (T002–T008)** → histoires.
- **US1 (T009–T015)** : dépend de la fondation ; T009 → T010 → T011 (même fichier store.go) ; T012 en parallèle ; T013 après T009–T012 ; T014–T015 à la fin.
- **US2 (T016–T023)** : dépend de US1 (les événements doivent être consignés pour être diffusés). T016 → T017 → T018 ; T019 en parallèle ; T020–T022 après T017 et T019.
- **US3 (T024–T031)** : dépend de la fondation et de T017 (follower) ; indépendant de US2 pour l'API et la console.
- **US4 (T032–T034)** : dépend de la fondation ; indépendant de US2 et US3.
- **Polish** : après les histoires retenues.

### Parallel Opportunities

- Fondation : T002 en parallèle de T003–T005.
- US1 : T012 (inbox) en parallèle de T009–T011 (store/queue).
- US2 : T019 (catalogue dans logs/live/web) en parallèle de T016–T018 (watcher).
- US3 : T026 et T028 en parallèle ; la console (T030–T031) en parallèle de l'API (T027–T029).
- US4 peut avancer en parallèle de US3.

## Parallel Example: User Story 3

```text
Task: "T027 [US3] GET /events dans api.go"
Task: "T030 [US3] onglet 7 dans tui_events.go"
Task: "T028 [P] [US3] openapi.json"
```

## Implementation Strategy

1. **MVP** : Phases 1–4 (fondation + US1 + US2) : tout est consigné et diffusé depuis le journal
   — c'est le principe demandé et le socle des webhooks.
2. **Incrément 2** : US3 (consultation, suivi, API à curseur, console).
3. **Incrément 3** : US4 (nettoyage horaire).
4. **Finition** : README, benchmark, validation quickstart ; commit par phase.
