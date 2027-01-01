# Tasks: Réception des SMS (relève de la boîte de réception du téléphone)

**Input**: Design documents from `specs/013-sms-reception/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/cli.md, contracts/api.md, contracts/console-web.md, quickstart.md

**Tests**: demandés (FR-021, principe IV ; SC-002, SC-003, SC-004, SC-005 vérifiés automatiquement) ;
bases temporaires, `fakePhone` étendu, `httptest`, données fictives uniquement (+6870000xx,
`example.nc`, `CRM-0001`), jamais de vrai téléphone ni de Bluetooth.

## Format: `[ID] [P?] [Story] Description`

---

## Phase 1: Setup

- [X] T001 Vérifier la base de départ : `task lint test` au vert sur la branche `013-sms-reception`

---

## Phase 2: Foundational (bloquant)

**Purpose**: stockage, réglages, accès MAP à la boîte de réception et relève partagée, dont
dépendent toutes les histoires.

- [X] T002 [P] bmessage.go : `parseBMessage` qui renvoie le texte entre `BEGIN:MSG` et `END:MSG` (CRLF final retiré, UTF-8, plusieurs BBODY concaténés) et une erreur si aucun corps (research.md R2) ; tests table dans bmessage_test.go (accents, emoji, multi-lignes, corps vide, bMessage tronqué)
- [X] T003 store.go et inbox.go : migration 5 qui crée les tables `inbox` et `inbox_seen` et leurs index (data-model.md `inbox.id`, `inbox.sender`, `inbox.number`, `inbox.received_at`, `inbox.fetched_at`, `inbox.text`, `inbox.fingerprint`, `inbox.stop_request`, `inbox.stop_applied_at`, `inbox.read_at`, `inbox_seen.device`, `inbox_seen.handle`, `inbox_seen.received_at`, `inbox_seen.inbox_id`) ; test dans store_test.go : une base en version 4 migre sans perte
- [X] T004 [P] inbox.go : `isStopRequest(text)` (minuscules, table d'accents, ponctuation retirée, espaces réduits, comparaison exacte à `stop`, `stop sms`, `arret`, `desabonner`, `unsubscribe` ; research.md R8, data-model.md `inbox.stop_request`) ; tests table dans inbox_test.go (« STOP », « Stop. », « ARRÊT », «  stop sms ! », « on s'arrête au stop » → faux)
- [X] T005 inbox.go : type `receivedSMS` et méthodes du store : `inboxSeen(device, handle)`, `markInboxSeen`, `insertReceived` (normalise l'expéditeur via `normalizeContactNumber` → `number` NULL si non numérique, R7 ; calcule `fingerprint` = sha256(sender|received_at|text), R4 ; pose `stop_request` ; renvoie « déjà connu » si l'empreinte existe), `getReceived(id)`, `listReceived(filtre)` (from, since, until, unread, stop, limit, offset ; ordre `received_at DESC`), `markReceivedRead(id)` (data-model.md `inbox.read_at`, jamais l'inverse), `unreadReceived()`, `countReceivedSince(t)` ; tests dans inbox_test.go
- [X] T006 inbox.go : rapprochement du carnet à l'affichage `resolveSender` (0 contact → numéro, 1 → alias/nom/identifiant client, ≥ 2 → `ambiguous` + alias ; `number` NULL → brut ; data-model.md « Expéditeur affiché ») ; tests dans inbox_test.go : inconnu, unique, ambigu, « INFO », numéro reçu sans indicatif rapproché
- [X] T007 contacts.go : `knownSettings` + validation de `inbox.enabled` (ParseBool), `inbox.interval` (10 s à 1 h, défaut 60 s), `inbox.retention` (format de `retention`, défaut 30 j, 0 = illimité) ; `config set inbox.enabled true` depuis faux/absent pose `inbox.since` (RFC 3339, interne, absent de `config list`) (data-model.md Réglages `inbox.enabled`, `inbox.interval`, `inbox.retention`, `inbox.since` ; research.md R5) ; tests dans contacts_test.go (valeurs invalides → code 2, réactivation qui déplace `inbox.since`)
- [X] T008 phone.go : interface `session` étendue avec `Inbox(ctx, since time.Time, offset, max int) ([]inboxEntry, error)` (handle, sender, timestamp, type, read) et `Message(ctx, handle string, wasUnread bool) (text string, restored bool, err error)` ; stubs dans `simSession` (demo_phone.go) pour compiler
- [X] T009 obex.go : implémentation `mapSession` : `SetFolder("telecom/msg/inbox")`, `ListMessages` avec `PeriodBegin`, `Fields`, `MaxCount`, `Offset` (R1) ; types `sms-gsm`/`sms-cdma` seuls ; `Timestamp` interprété en heure locale (R3) ; `Message1.Get` vers un fichier temporaire 0600 avec attente de fin du transfert, `parseBMessage`, suppression du fichier ; si `wasUnread`, relecture de `Read` et remise à `false` via `Properties.Set` (R2) ; échec d'accès → message français de R12 (FR-019)
- [X] T010 cli_test.go : `fakePhone` gagne une boîte de réception en mémoire (handles, renumérotation, MMS, non-lus), compte les `Inbox`/`Message` et enregistre toute modification (suppression, déplacement, lu) pour SC-005 ; option pour simuler un téléphone qui passe le message à lu au `Get`
- [X] T011 inbox_fetch.go : `fetcher` partagé (inbox fetch, serve, demo) : point de départ = max(`inbox.since` ou `--since`, maintenant − `inbox.retention`) (R5) ; pagination 100 ; poignées déjà vues ignorées ; `Message` des seules nouvelles ; `insertReceived` puis `markInboxSeen` ; arrêt anticipé sur `wake`, 200 nouveaux ou 60 s (R6) ; résultat `{seen, new, skipped, restored_unread, stopped_early}` (data-model.md Relève) ; événements `slog` `sms_received` (id), `inbox_fetched` (count), `inbox_unread_restored` (count), sans numéro ni texte (FR-017)
- [X] T012 inbox_test.go : tests du fetcher avec `fakePhone` : nouveaux SMS enregistrés ; 100 relèves → aucun doublon (SC-002) ; renumérotation → aucun doublon ; MMS et corps vide ignorés ; SMS antérieurs à `inbox.since` ignorés ; non-lu remis à non lu et compté ; arrêt sur `wake` ; aucune modification du téléphone (SC-005) ; journaux texte et JSON sans numéro ni texte (SC-004)

**Checkpoint**: `task lint test` au vert ; la relève fonctionne en test, aucune commande encore exposée.

---

## Phase 3: User Story 1 - Recevoir les SMS pendant que `bsms serve` tourne (Priority: P1) 🎯 MVP

**Goal**: `serve` relève la boîte de réception entre deux envois, sans jamais retarder un SMS urgent.

**Independent Test**: `serve` avec `fakePhone`, réception active : un SMS ajouté au téléphone est en base à la relève suivante ; avec un SMS en file, l'envoi passe d'abord.

### Tests

- [X] T013 [P] [US1] serve_test.go : réception active → SMS relevé après l'intervalle et `sms_received` journalisé ; réception désactivée → aucun appel `Inbox` (US4 sc. 4) ; file non vide → l'envoi part avant la relève et la relève s'arrête dès qu'un SMS est mis en file (SC-003) ; téléphone en échec → `inbox_failed` sans contenu, `serve` continue et réessaie (FR-007), recul des envois inchangé

### Implementation

- [X] T014 [US1] queue.go : dans `pass.watch`, après une passe : si `inbox.enabled`, file vide et `inbox.interval` écoulé → relève sous le verrou de transfert (attente bornée, sinon reportée), dans sa propre session ; échec → `inbox_failed` (cause sans contenu), nouvel essai à l'intervalle suivant (research.md R6)
- [X] T015 [US1] serve.go et api.go : brancher le fetcher dans `serve` ; état de la dernière relève (`last_fetch`, `last_error`) exposé dans `/health` sous `inbox` (contracts/api.md) ; test dans api_test.go

**Checkpoint**: US1 complète (vérifiable par `sqlite3` ou par les tests).

---

## Phase 4: User Story 2 - Consulter les SMS reçus (Priority: P1)

**Goal**: lister, afficher, filtrer les SMS reçus en CLI, API, console et web.

**Independent Test**: base avec SMS reçus fictifs : `inbox list`, `inbox show`, `GET /inbox` renvoient les mêmes SMS ; onglet 6 et carte web corrects.

### Tests

- [X] T016 [P] [US2] inbox_cli_test.go : `inbox list` (ordre, `●`, `⚑`, ambigu, « N non lus »), filtres `--from` alias/groupe/numéro, `--since`, `--until`, `--unread`, `--stop`, `--limit` ; `list` ne marque pas lu ; `inbox show` texte complet + identifiant client, marque lu (aussi en `--json`), `--keep-unread` ; id inconnu → code 1 ; JSON stable (contracts/cli.md) ; mode masqué : ni numéro complet ni texte complet
- [X] T017 [P] [US2] api_test.go : `GET /inbox` (filtres, limit 1–100, offset, 400, 401), `GET /inbox/{id}` (200, 404 « SMS reçu introuvable ») ; l'API ne marque jamais lu (contracts/api.md)
- [X] T018 [P] [US2] tui_test.go : onglet 6 « Reçus » avec compteur de non-lus, `:inbox`/`:reçus`, `/` filtre, `entrée` ouvre le détail et marque lu, nouveau SMS visible au tic, mode masqué (contracts/console-web.md)
- [X] T019 [P] [US2] web_test.go et metrics_test.go : carte « SMS reçus 24 h » (nombre, écart, « réception désactivée ») ; aucune page web ne contient l'expéditeur ni le texte (FR-012b)
- [X] T020 [P] [US2] inbox_cli_test.go : `inbox stop` : contact unique → `sms_opt_out` posé à la date du SMS et `stop_applied_at` ; déjà refusant → code 0 rien de changé ; inconnu ou ambigu → code 1 ; SMS sans mot-clé → code 1 (data-model.md Transitions STOP)

### Implementation

- [X] T021 [US2] inbox_cli.go : groupe `bsms inbox`, sous-commandes `list` et `show [--keep-unread]` (sorties humaines via `a.display` du mode masqué, JSON `{"sms":…,"total","unread"}` et objet SMS de contracts/api.md) ; enregistrement dans cli.go
- [X] T022 [US2] inbox_cli.go et inbox.go : `inbox stop <id>` (data-model.md Transitions STOP, `inbox.stop_applied_at`, `contact.sms_opt_out`) ; ligne « désinscription : demandée — bsms inbox stop N » ou « appliquée le … » dans `show`
- [X] T023 [US2] api.go et openapi.json : routes `GET /inbox`, `GET /inbox/{id}` dans la table des routes, mêmes authentification et format d'erreur que `/messages` ; `"simulation": true` en démo ; schémas `ReceivedSMS`, `InboxList`, `health.inbox` dans openapi.json
- [X] T024 [US2] tui_inbox.go, tui.go, tui_view.go : vue « Reçus » ajoutée à `tuiViewOrder` (touche 6), titre `6 reçus (N)`, lignes, filtre, détail qui marque lu, lecture seule, rafraîchie par le tic existant, masquée via `display`
- [X] T025 [US2] web.go et metrics.go : carte « SMS reçus 24 h » + écart à la période précédente, ou « réception désactivée »

**Checkpoint**: US1 + US2 = réception utilisable de bout en bout avec `serve`.

---

## Phase 5: User Story 3 - Relever à la demande, sans `serve` (Priority: P2)

**Goal**: `bsms inbox fetch [--since]` relève en une commande.

**Independent Test**: avec `fakePhone`, `inbox fetch` annonce « 1 nouveau SMS » puis « aucun nouveau SMS ».

- [X] T026 [P] [US3] inbox_cli_test.go : `inbox fetch` : « N nouveaux SMS (M vus sur le téléphone) », « aucun nouveau SMS » (code 0) ; réception désactivée → code 1 avec la commande d'activation ; téléphone injoignable → code 1 ; `--since 7d` importe un SMS de 3 jours une seule fois ; `--since` > `inbox.retention` → code 2 ; verrou occupé → « téléphone occupé (envoi ou relève en cours) » ; JSON `{"new","seen","stopped_early"}`
- [X] T027 [US3] inbox_cli.go : sous-commande `inbox fetch [--since <durée>]` (même verrou et `--timeout` que `queue poll`, même ouverture de session) appelant le fetcher (research.md R5, contracts/cli.md)
- [X] T027a [US3] inbox_cli.go, inbox_cli_test.go : `inbox fetch --watch [--interval]` (FR-008a, contracts/cli.md) : une ligne (ou une ligne JSON) par nouveau SMS, échec signalé sans arrêt, refus code 1 si un `serve` relève déjà, `--interval` hors 10s–1h → code 2, arrêt propre sur annulation du contexte

---

## Phase 6: User Story 4 - Garder la maîtrise des SMS stockés (Priority: P2)

**Goal**: conservation automatique et effacement explicite, base locale seulement.

**Independent Test**: `inbox.retention 1d` sur une base avec des SMS de 2 jours → supprimés au nettoyage ; `inbox purge --force` vide la table.

- [X] T028 [P] [US4] inbox_test.go et inbox_cli_test.go : conservation 30 j par défaut, 0 = illimité ; STOP non appliqué d'un contact unique non refusant conservé (R9) ; `inbox_seen` élagué à la même date et jamais par `purge` (un SMS effacé ne revient pas à la relève suivante) ; `inbox purge` : confirmation `[o/N]`, `--force` obligatoire hors terminal et en `--json`, `--older-than`, `--before`, JSON `{"removed":N}` ; téléphone jamais touché
- [X] T029 [US4] store.go et inbox.go : nettoyage à l'ouverture et dans `serve` étendu à `inbox` (`received_at` < maintenant − `inbox.retention`, exception R9) et à `inbox_seen` (data-model.md `inbox_seen.received_at`, `inbox_seen.inbox_id` → NULL à l'effacement)
- [X] T030 [US4] inbox_cli.go : `inbox purge [--older-than|--before] [--force]` (même règle de confirmation que `queue purge`)

---

## Phase 7: User Story 5 - Voir des SMS entrants dans la démo (Priority: P3)

**Goal**: `bsms demo` montre la réception sans téléphone.

**Independent Test**: `demo` deux minutes → `inbox list` sur la base de démo montre des SMS fictifs.

- [X] T031 [P] [US5] demo_test.go : avec une horloge accélérée, la boîte simulée reçoit des SMS (contacts fictifs, inconnus +6870000xx, « INFO », « STOP ») et la démo les relève ; aucun numéro réel ; `GET /inbox` porte `"simulation": true`
- [X] T032 [US5] demo_phone.go : `simSession.Inbox`/`Message` réels sur une boîte en mémoire de `simPhone` (research.md R11)
- [X] T033 [US5] demo_traffic.go et demo.go : dépôt d'un SMS fictif toutes les 30 à 90 s ; la démo active `inbox.enabled` sur sa base et relève comme `serve`

---

## Phase 8: Polish & Cross-Cutting

- [ ] T034 [P] README.md : section « Réception des SMS » (activation, `inbox fetch|list|show|stop|purge`, réglages, API `/inbox`, console onglet 6, carte web, confidentialité : rien n'est modifié sur le téléphone, journaux sans contenu, conservation ; pas de table d'archive : `inbox.retention 0` garde tout dans `inbox`, export par `inbox list --json` ou `GET /inbox` ; `inbox fetch --watch` ; serve relève même avec `--no-poll`)
- [ ] T035 Relecture : `grep` de `slog` dans inbox*.go, queue.go, serve.go → aucun numéro ni texte ; tout affichage humain d'expéditeur ou de texte passe par `display` (014)
- [ ] T036 Dérouler quickstart.md sections 1 et 2 ; `task lint && task test build && go test -race ./...` au vert ; section 3 (téléphone réel) seulement avec l'accord explicite de l'utilisateur

---

## Dependencies & Execution Order

- Setup (T001) → Foundational (T002–T012) → US1 (T013–T015) → US2 (T016–T025) → US3 (T026–T027) → US4 (T028–T030) → US5 (T031–T033) → Polish (T034–T036).
- Dans la fondation : T003 → T005 → T006 ; T008 → T009, T010 → T011 → T012 ; T002, T004, T007 indépendants.
- US3, US4 et US5 ne dépendent que de la fondation ; US3/US4/US2 partagent inbox_cli.go (séquentiel : T021, T022, T027, T030).
- Même fichier = séquentiel : inbox.go (T003–T006, T022, T029), api.go (T015, T023), store.go (T003, T029).

## Parallel Opportunities

- T002, T004, T007 en parallèle (fichiers différents).
- Tests US2 T016–T020 en parallèle ; puis T023, T024, T025 en parallèle (api, tui, web).
- US5 (demo*.go) en parallèle de US3/US4 une fois la fondation faite.
- T034 en parallèle de tout.

## Implementation Strategy

1. MVP : fondation + US1 + US2 (recevoir sans consulter n'a pas de valeur : les deux P1 vont ensemble).
2. US3 (relève ponctuelle, utile au diagnostic sur le vrai téléphone).
3. US4 (conservation, purge) puis US5 (démo).
4. Polish, quickstart (téléphone réel avec accord), PR, release v0.18.0.
