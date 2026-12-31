# Tasks: API locale d'envoi de SMS (`bsms serve`)

**Input**: Design documents from `specs/007-local-api/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/http.md, contracts/cli.md, quickstart.md

**Tests**: demandés (principe IV, scénarios de test indépendants de la spec) ; `httptest`,
`fakePhone`, bases et dossiers temporaires, jamais de vrai téléphone.

## Format: `[ID] [P?] [Story] Description`

## Phase 1: Setup

- [X] T001 Vérifier la base de départ : `gofmt -l . && go vet ./... && go test ./...` au vert sur la branche `007-local-api`
- [X] T002 [P] Copier Swagger UI (`swagger-ui-dist` 5.x : `swagger-ui-bundle.js`, `swagger-ui.css`, `LICENSE`) dans web/docs/, écrire web/docs/index.html (URL `/openapi.json`, sans ressource externe) et web/docs/VERSION (research.md R10)
- [X] T003 [P] Créer assets.go : `go:embed openapi.json web/docs` (openapi.json initial : squelette OpenAPI 3.1 avec `info`, `servers` http://127.0.0.1:8080, schéma de sécurité Basic)

---

## Phase 2: Foundational (bloquant)

- [X] T004 Migration 3 (data-model.md « Migration 3 ») : table `api_message`, colonne `sms.message_id`, index ; `purge`, `purgeQueue` et `deleteSMS` suppriment les `api_message` sans SMS, dans store.go
- [X] T005 Test migration : base v2 avec SMS existants → v3 sans perte, `message_id` NULL ; purge des messages orphelins, dans store_test.go
- [X] T006 Extraire de `send` `prepareRecipients(st, dest)` (numéro normalisé, ou alias/groupe via `resolve`) et `prepareText(text)` (normalisation, ≤ 3 SMS) sans changer `send` (research.md R11) dans cli.go ; tests existants de `send` au vert
- [X] T007 Réglages `api.user` et `api.password` (data-model.md `Réglages.api.user`, `Réglages.api.password`) dans `knownSettings`, masquage `********` dans `config list`, `ensureAPICredentials(st)` (mot de passe crypto/rand 20 car. base62 si absent ; R4) dans contacts.go et contacts_cli.go
- [X] T008 Test réglages : validation, génération unique, masquage dans `config list`, `config get api.password` en clair, dans contacts_cli_test.go
- [X] T009 Ajouter à `pass.watch` un canal `wake <-chan struct{}` (nil accepté) qui interrompt l'attente et remet le délai à zéro, sondage de la base conservé (research.md R7) dans queue.go
- [X] T010 Test `watch` : réveil par le canal avant les 2 s, sans canal comportement inchangé, dans queue_test.go
- [X] T011 Squelette `newAPI(st, cfg) http.Handler` : vérification `Host` (421), Basic auth en temps constant (401 + `WWW-Authenticate`), `Content-Type` JSON exigé sur POST (415), corps ≤ 64 Kio (413), réponses `ErrorResponse {code,message,data}` en français, journal par requête sans corps (méthode, motif, statut, durée) (research.md R3, R13) dans api.go
- [X] T012 Tests du squelette : Host refusé, sans auth, mauvais mot de passe, mauvais Content-Type, corps trop gros, routes publiques sans auth, journal sans donnée personnelle, dans api_test.go

**Checkpoint**: base migrée, validation partagée, handler sécurisé, boucle réveillable.

---

## Phase 3: User Story 1 - Envoyer un SMS par une requête HTTP (P1) 🎯 MVP

**Goal**: `POST /messages` met en file (alias, groupes, numéros) et réveille l'envoi.

**Independent Test**: handler `httptest` + `fakePhone` : 202 `Pending`, puis SMS `sent` dans l'historique après une passe.

### Tests

- [X] T013 [P] [US1] Tests `POST /messages` et `/message` : 202 avec `id` généré, `recipients` en `Pending`, extension `bsms.sms[]` ; numéro + alias + groupe dédoublonnés ; destinataire introuvable → 400 avec `data.phoneNumber` et suggestion, rien en file ; texte vide ou > 3 SMS → 400 ; `id` existant → 409 sans mise en file ; `ttl`+`validUntil` → 400 ; `dataMessage`/`mmsMessage`/`isEncrypted:true`/`scheduleAt` → 400 ; champs ignorés acceptés ; `message` déprécié accepté ; priorité entière et chaîne (R9) ; échéance par défaut 24 h, dans api_test.go

### Implementation

- [X] T014 [US1] `enqueueMessage(id, recipients, text, enc, n, prio, deadline)` : insère `api_message` et ses SMS (groupe d'origine par destinataire) en une transaction, `errMessageExists` si l'id existe (data-model.md `Message API.id`, `Message API.destinataires`, `Message API.échéance`) dans store.go
- [X] T015 [US1] Handler `POST /messages` (+ `/message`) : décodage strict des champs connus, validation (data-model.md `Message API.id`, `Message API.texte`, `Message API.destinataires`, `Message API.priorité`, `Message API.échéance` ; research.md R2, R9, R11), id généré 21 car. base62, mise en file, réveil non bloquant, 202 (contracts/http.md) dans api.go
- [X] T016 [US1] Correspondance des états file → API et état global du message, champ `error`, extension `bsms` (research.md R8) dans api.go
- [X] T017 [US1] Commande `bsms serve` minimale : `--port` (défaut 8080, 0 = libre), écoute 127.0.0.1 et ::1 (IPv6 absent → avertissement), identifiants assurés au démarrage, lignes de démarrage (contracts/cli.md), `watch` avec canal de réveil alimenté par l'API, dans serve.go ; enregistrée dans `newRootCmd` de cli.go
- [X] T018 [US1] Test `serve` sur `--port 0` : écoute seulement sur la boucle locale, POST réel via `http.Client` → SMS envoyé par `fakePhone`, dans serve_test.go

**Checkpoint**: démo httpie possible (faux téléphone).

---

## Phase 4: User Story 2 - Suivre l'état d'un message (P1)

**Goal**: `GET /messages/{id}`, `GET /messages`, `DELETE /messages/{id}`.

**Independent Test**: message traité par `fakePhone` (envoyé, rejeté, inconnu) → états attendus.

- [X] T019 [P] [US2] Tests : `GET /messages/{id}` (+ `/message/{id}`) après `sent` → `Processed`, `rejected` → `Failed` + cause, `unknown` → `Processed` + `error` « ne pas renvoyer », `expired` → `Failed` ; inconnu → 404 ; liste filtrée/paginée (`state`, `limit`, `offset`, plus récents d'abord, 400 si invalide) ; `DELETE` annule les SMS en attente → `Cancelled`, 404 si inconnu, dans api_test.go
- [X] T020 [US2] `getMessage(id)`, `listMessages(state, limit, offset)`, `cancelMessage(id)` (annule les SMS `pending` via la logique de `cancel`) dans store.go
- [X] T021 [US2] Handlers `GET /messages/{id}`, `GET /message/{id}`, `GET /messages`, `DELETE /messages/{id}` (contracts/http.md) dans api.go

---

## Phase 5: User Story 3 - Démon unique avec traitement de fond (P1)

**Goal**: instance unique, `--no-poll`, `/health`, arrêt propre, sondage 500 ms.

**Independent Test**: `serve` sur base jetable : SMS déposé par `send --queue --no-poll` envoyé sans HTTP ; second `serve` refusé ; SIGTERM → code 0.

- [X] T022 [P] [US3] Tests : second `serve` sur la même base → code 1 « tourne déjà (port n) » ; port occupé → code 1 citant `--port` ; `--port 70000` → code 2 ; passe au démarrage si SMS en attente ; SMS ajouté hors API envoyé ; `--no-poll` → rien n'est envoyé, avertissement, `/health` `poll: warn` ; `/health` `pass` et `queue:pending` ; annulation du contexte → arrêt, code 0, dans serve_test.go
- [X] T023 [US3] Verrou `<base>.serve.lock` + état JSON `{port, poll}` (data-model.md `Instance serve` ; research.md R6) : `openStore` garde le chemin de la base ; `serveLock(path)` et `readServeState(path)` dans serve.go et store.go
- [X] T024 [US3] `--no-poll` (FR-009b), `GET /health` (contracts/http.md), sondage de la base toutes les 500 ms (research.md R7), arrêt propre (`Shutdown` 5 s puis fin de `watch`), journal `eventLogger` + requêtes, `--json` en JSON Lines (research.md R13) dans serve.go et api.go

---

## Phase 6: User Story 4 - La CLI cohabite avec `serve` (P2)

**Goal**: `send --queue` réveille `serve` et suit ses SMS, sans HTTP.

**Independent Test**: état `serve` simulé (verrou tenu par le test, `poll: true`) : SMS passés `sent` par le test → code 0 ; rien ne bouge → code 4 après `--timeout`.

- [X] T025 [P] [US4] Tests : `serve` actif → « pris en charge par bsms serve », signal reçu, codes 0/1/3/4 selon l'état final de ses SMS, JSON `poll` + `"via": "serve"` ; `serve --no-poll` actif → passe 006 ; absent → passe 006 ; `--no-poll` inchangé, dans queue_test.go
- [X] T026 [US4] Dans `pollQueued` : si `readServeState` indique un `serve` avec envoi, `followQueued(ctx, st, ids)` (relecture toutes les 250 ms jusqu'à états finaux ou `--timeout`), bilan `passSummary` de ses SMS, affichage animé « pris en charge par bsms serve » ou ligne brute (research.md R12 ; contracts/cli.md) dans cli.go

---

## Phase 7: User Story 5 - Découvrir l'API (P2)

**Goal**: `/openapi.json` complet et Swagger UI hors ligne sur `/docs/`.

**Independent Test**: routes servies sans auth ; chaque route du handler décrite dans l'OpenAPI et inversement.

- [X] T027 [P] [US5] Tests : `/openapi.json` JSON valide `openapi: 3.1.x`, ensemble des chemins+méthodes = routes du handler ; `/docs/` et ses fichiers servis avec le bon type, sans URL externe dans index.html, dans api_test.go
- [X] T028 [US5] Compléter openapi.json : toutes les routes, schémas `Message`, `TextMessage`, `GetMessageResponse`, `RecipientState`, `ProcessingState`, `ErrorResponse`, `HealthResponse`, extension `bsms`, exemples à numéros fictifs, descriptions en français
- [X] T029 [US5] Servir `/openapi.json` et `/docs/` (redirection `/docs` → `/docs/`) depuis l'embed dans api.go

---

## Phase 8: Polish & Cross-Cutting

- [X] T030 [P] README : section « API locale (bsms serve) » (démarrage, conteneur Podman/Quadlet selon research.md R15, identifiants, httpie et curl à numéros fictifs, compatibilité SMS Gateway et écarts, états, `--no-poll`, sécurité boucle locale), unité systemd `--user` `bsms-serve.service` recommandée, `send --queue` avec `serve`, réglages `api.*` dans README.md
- [X] T031 [P] Aide : `Long`/`Example` de `serve`, mention de `serve` dans le `Long` de la racine, de `send` et de `queue` dans serve.go, cli.go, queue_cli.go
- [X] T032 Vérifier SC-005 : aucun numéro, alias, nom ni texte dans les journaux de `serve` (test dédié sur le journal complet d'un scénario) dans serve_test.go
- [X] T033 `gofmt -l .`, `go vet ./...`, `go test ./...` ; binaire `CGO_ENABLED=0` ; quickstart.md étapes 1–11 sur base jetable avec faux téléphone
- [X] T034 Revue de code (agent) des changements, corrections

---

## Dependencies

- Setup (T001–T003) → Foundational (T004–T012) → US1 (T013–T018).
- US2 (T019–T021) dépend de US1 (T014–T016).
- US3 (T022–T024) dépend de T017.
- US4 (T025–T026) dépend de T023.
- US5 (T027–T029) dépend de T003 et T011 ; indépendante de US2–US4.
- Polish après toutes les stories.

## Parallel Opportunities

- T002 ∥ T003 ; T005 ∥ T008 ∥ T010 ∥ T012 une fois leurs implémentations faites (fichiers de test distincts sauf T010/T005).
- Après US1 : US2, US3, US5 peuvent avancer en parallèle (api.go partagé : sérialiser les modifications de ce fichier).
- T030 ∥ T031.

## Implementation Strategy

1. MVP = Phases 1–3 : `bsms serve` + `POST /messages` → démo httpie avec faux téléphone.
2. Puis US2 (suivi) et US3 (robustesse du démon), US4 (CLI), US5 (Swagger).
3. Polish, PR, CI, release v0.7.0, puis démo réelle manuelle avec accord.
