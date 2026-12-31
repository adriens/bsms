# Tasks: Mode démo `bsms demo`

**Input**: Design documents from `specs/011-demo-mode/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/cli.md,
contracts/http.md, quickstart.md

**Tests**: demandés (SC-004 « vérifié par des tests automatiques », principe IV) : dossiers
temporaires (`app.demoDir`), `simPhone` et générateur à graine fixe et délais nuls, horloge
injectée, `newPhone` piégé (échoue s'il est appelé), serve de démo sur port 0, console pilotée sans
terminal (`newTestTUI`). Données fictives uniquement (+6870000xx, `example.nc`, `CRM-00xx`).

## Format: `[ID] [P?] [Story] Description`

---

## Phase 1: Setup

- [ ] T001 Vérifier la base de départ : `task lint test` au vert sur `011-demo-mode` rebasée sur main (v0.15.0)
- [ ] T002 Amender le principe I dans .specify/memory/constitution.md (`bsms serve` et `bsms demo`, mêmes garanties ; version 1.3.0, Last Amended 2027-01-01, rapport de synchronisation en tête) et le committer seul, avec sa justification (research.md R11)

---

## Phase 2: Foundational (bloquant)

**Purpose**: base de démo marquée, téléphone simulé, garde-fou et serve paramétrable, dont
dépendent toutes les histoires.

- [ ] T003 Charger `store.demo` à l'ouverture (réglage `demo` = `1`, absent de `knownSettings`) dans store.go (data-model.md « Base de démo » : réglage `demo`, `store.demo`)
- [ ] T004 Ajouter `errDemoStore` et le garde-fou au début de `pass.run` : base de démo + téléphone qui n'est pas un `simPhone` → échec « base de démo : aucun envoi réel depuis cette base (bsms demo) » dans queue.go (research.md R3)
- [ ] T005 [P] Créer `simPhone`/`simSession` dans demo_phone.go : appareil fictif `02:00:00:00:00:00` « Téléphone simulé », `Send` avec délai injectable et tirage accepté/`errRefused`/`errUnknown`/échec de transfert, coupures planifiées (première à 2–3 min, puis toutes les 6–12 min, 30–60 s) pendant lesquelles `Open` échoue (research.md R1 ; data-model.md `simPhone.rand`, `simPhone.delay`, `simPhone.outages`, `simPhone.now`)
- [ ] T006 Créer demo.go : dossier de démo (`app.demoDir`, défaut `~/.config/bsms/demo`, 0700), `openDemoStore(create)` qui refuse un fichier non marqué, prépare une base neuve sous `bsms.db.new` (migrations, réglages `demo`, `api.user`/`api.password` = `demo`), la ferme puis la renomme (research.md R2 ; data-model.md « Base de démo » : Dossier, Base, Préparation, réglages `api.user`, `api.password`)
- [ ] T007 Refactorer `a.serve(ctx, st, port, poll)` en `a.serve(ctx, st, serveOptions)` dans serve.go (port, poll, téléphone, dossier de verrou, `demo`), sans changer `bsms serve` ; adapter serve_test.go (research.md R7)
- [ ] T008 [P] Tests fondation dans demo_test.go : base neuve marquée et identifiants demo/demo ; fichier non marqué refusé ; `bsms.db.new` laissé par une préparation interrompue ignoré puis remplacé ; `pass.run` sur base de démo avec un faux téléphone → `errDemoStore` et aucun `Send` ; `simPhone` à graine fixe : proportions approchées sur 1 000 envois, `Open` échoue dans une fenêtre de coupure, `Send` interrompu par le contexte

**Checkpoint**: `task lint test` au vert ; `bsms serve` inchangé (serve_test.go).

---

## Phase 3: User Story 1 - Voir le tableau de bord vivre en une commande (Priority: P1) 🎯 MVP

**Goal**: `bsms demo` démarre, peuple la base (carnet + 7 jours), génère du trafic, signale la
simulation partout, s'arrête proprement.

**Independent Test**: `bsms demo` sur un dossier vierge → tableau de bord peuplé avec écarts, nouveaux SMS dans la minute, bandeau SIMULATION.

- [ ] T009 [P] [US1] Carnet fictif dans demo.go : 30 contacts `demo-01`…`demo-30` à fiche complète, 3 ayant refusé les SMS, 4 groupes dont un avec un contact ayant refusé, écrits par `addContact`/`createGroup`/`changeMembers` à la préparation (data-model.md « Carnet fictif » ; spec FR-017)
- [ ] T010 [US1] Historique fictif dans demo.go : ~7 jours, 150–400 SMS/jour selon heure et jour, une transaction, états et priorités selon les proportions, segments et encodage calculés par segments.go (data-model.md « Historique fictif » : `sms.enqueued_at`, `sms.finished_at`, `sms.deadline`, `sms.state`, `sms.priority`, `sms.segments`, `sms.encoding`, `sms.alias`, `sms.group_name`, `sms.device`, `sms.attempts` ; research.md R5)
- [ ] T011 [P] [US1] Générateur de trafic dans demo_traffic.go : intervalles exponentiels selon le rythme, tirages destinataire/priorité/échéance/texte, banque de textes fictifs (dont longs et emoji), soumission par `apiRecipients` + `enqueueMessage` puis `wake`, refus des SMS respecté sans `ignoreOptOut` (research.md R6 ; data-model.md `demoTraffic.pace`, `demoTraffic.rand`, `demoTraffic.now`, `demoTraffic.sleep`, `demoTraffic.wake`)
- [ ] T012 [US1] Commande `bsms demo` (`newDemoCmd`) dans demo.go et enregistrement dans cli.go : port 8090, ouverture de la base de démo (BSMS_DB ignoré), carnet + historique si base neuve, `a.serve` avec `simPhone`, verrou de transfert du dossier de démo, générateur lancé après l'écoute ; `newPhone` jamais appelé (contracts/cli.md ; data-model.md `demoRun.dir`, `demoRun.port`)
- [ ] T013 [US1] Bannière de démarrage « SIMULATION : aucun SMS ne sera envoyé », base, accueil, tableau de bord, identifiants, rythme (contracts/cli.md) dans serve.go/logs.go
- [ ] T014 [P] [US1] Simulation visible côté web : `apiServer.simulation`, `"simulation": true` et description du contrôle `poll` dans `/health` (api.go), bandeau SIMULATION et titre « [démo] » dans web/ui/layout.html, style.css, web.go (contracts/http.md)
- [ ] T015 [US1] Tests US1 dans demo_test.go : démo sur port 0 et dossier temporaire avec `newPhone` piégé → `/health` contient `simulation`, `/dashboard` (demo/demo) contient le bandeau et des barres non vides ; historique : ≥ 1 000 lignes, chaque état final présent, `deadline > enqueued_at` partout ; carnet : 30 contacts, 3 refus ; générateur à graine fixe : ≥ 5 SMS/min en normal sur horloge simulée ; arrêt par annulation du contexte → nil ; `serve` réel sans champ `simulation` (web_test.go/api_test.go)

**Checkpoint**: MVP — `bsms demo` montre un tableau de bord vivant sans téléphone.

---

## Phase 4: User Story 2 - Voir tous les cas, y compris les problèmes (Priority: P1)

**Goal**: coupures, rejets, inconnus jamais relancés, expirations ; journal sans texte, préfixé.

**Independent Test**: 5 min de démo → chaque état de SMS et du service apparu.

- [ ] T016 [US2] Échéances courtes (10 % à 45 s) dans demo_traffic.go et vérification que la passe de démo suit les coupures de `simPhone` avec son délai avant nouvel essai (« téléphone injoignable » dans le statut et le tableau de bord) dans serve.go (research.md R1, R6)
- [ ] T017 [P] [US2] Journal de démo : préfixe « démo · » en texte et `"simulation": true` en JSON Lines, sans numéro ni texte, dans logs.go et events.go (research.md R10 ; spec FR-012)
- [ ] T018 [US2] Tests US2 dans demo_test.go : sur horloge simulée de 5 min avec graine fixe, états `sent`, `rejected`, `unknown`, `expired`, `cancelled` (refus des SMS) atteints et statut injoignable publié ; un SMS `unknown` n'est jamais renvoyé (`Send` appelé une fois) ; journal sans aucun numéro ni texte des SMS générés, chaque ligne préfixée

**Checkpoint**: tous les états visibles ; les règles de la vraie file s'appliquent.

---

## Phase 5: User Story 3 - Envoyer ses propres SMS fictifs dans la démo (Priority: P2)

**Goal**: SMS soumis par l'API de la démo traités comme les autres ; vraies commandes d'envoi refusées sur la base de démo.

**Independent Test**: `POST /messages` (demo/demo) → état final simulé ; `bsms send` avec `BSMS_DB` sur la base de démo → code 1.

- [ ] T019 [US3] Message d'erreur et code 1 de `bsms send` et `bsms queue poll` sur base de démo (garde-fou T004), `send --queue --no-poll` permis, aide de `send` inchangée ; vérifier dans cli.go/queue_cli.go que le message arrive avant toute ouverture Bluetooth (contracts/cli.md « Commandes d'envoi sur une base de démo »)
- [ ] T020 [US3] Tests US3 dans demo_test.go et cli_test.go : `POST /messages` vers +687000099 → même réponse que serve, SMS final atteint via `GET /messages/{id}` ; `bsms send` sur base de démo → code 1, message, aucun appel au faux téléphone ; `send --queue --no-poll` → mis en file ; `queue list` sur base de démo → SMS de la démo seulement

**Checkpoint**: intégration testable sans risque.

---

## Phase 6: User Story 5 - Voir la démo dans la console et sur le web (Priority: P2)

**Goal**: `bsms demo --console` (même processus, pages servies) et `bsms console --demo`.

**Independent Test**: `bsms demo --console` + navigateur → mêmes SMS, évoluent ensemble ; `q` arrête tout (code 0).

- [ ] T021 [US5] Bandeau « SIMULATION » dans l'en-tête de la console dès que `st.demo`, et `simPhone` comme téléphone des passes de la console sur base de démo, dans tui.go et tui_view.go (research.md R8, R9 ; spec FR-019)
- [ ] T022 [US5] Option `--demo` de `bsms console` et `bsms contact console` : ouverture de la base du dossier de démo, base absente → code 1 « aucune base de démo : lancez d'abord bsms demo », dans tui.go, contacts_cli.go et demo.go (contracts/cli.md « bsms console --demo »)
- [ ] T023 [US5] `bsms demo --console` dans demo.go/serve.go : serve + générateur en arrière-plan sans journal à l'écran, console sur une seconde connexion à la base de démo, ligne d'état avec adresse du tableau de bord et identifiants, sortie de la console → annulation et attente de la démo, code 0 ; hors terminal ou avec `--json` → usage (code 2) (research.md R8 ; data-model.md `demoRun.console`)
- [ ] T024 [US5] Tests US5 dans demo_test.go et tui_test.go : console sur base de démo → bandeau présent, passe de la console sur base de démo → `simPhone` utilisé, faux téléphone jamais appelé ; `console --demo` sans base → code 1 ; une écriture par une autre connexion est vue par la console (data_version) ; `--console --json` → code 2

**Checkpoint**: console et web vivent ensemble.

---

## Phase 7: User Story 4 - Régler la démo (Priority: P3)

**Goal**: `--port`, `--pace`, `--no-history`, `--no-traffic`, `--reset`.

**Independent Test**: `--pace charge` → nettement plus de SMS/min ; `--reset` → base neuve.

- [ ] T025 [US4] Options `--pace calme|normal|charge` (`chargé` accepté ; inconnu → code 2), `--no-history`, `--no-traffic` dans demo.go (contracts/cli.md ; data-model.md `demoRun.pace`, `demoRun.history`, `demoRun.traffic`)
- [ ] T026 [US4] `--reset` dans demo.go : refus pendant une démo (verrou de serve tenu), refus d'une base non marquée, suppression de `bsms.db`, `-wal`, `-shm` puis base neuve (research.md R2 ; data-model.md `demoRun.reset`)
- [ ] T027 [US4] Port occupé : erreur de serve complétée par « choisissez un autre port avec --port », code 1, dans serve.go/demo.go
- [ ] T028 [US4] Tests US4 dans demo_test.go : `charge` produit ≥ 3× plus de SMS que `normal` sur la même horloge simulée ; `--no-traffic` n'en produit aucun ; `--no-history` → aucune ligne `sms` à la création ; `--reset` remplace la base (contact ajouté disparu), refusé si base non marquée ou démo en cours ; port occupé → message et code 1 ; deux démos → seconde refusée

**Checkpoint**: toutes les histoires fonctionnelles.

---

## Phase 8: Polish & Cross-Cutting Concerns

- [ ] T029 [P] Aides : Long/Example de `bsms demo`, option `--demo` dans l'aide de `bsms console`, exemple `bsms demo` dans l'aide racine (cli.go, demo.go, tui.go)
- [ ] T030 [P] README.md : section « Mode démo » (lancement, identifiants, console, réglages, base dédiée, garanties : aucun SMS, vraie base intacte)
- [ ] T031 Vérifier que la vraie base n'est jamais ouverte par `bsms demo` (test : `openStore` de l'app piégé) et que la vraie base reste identique octet pour octet (SC-005) dans demo_test.go
- [ ] T032 `task lint test build` et `go test -race ./...` au vert
- [ ] T033 Dérouler quickstart.md avec le vrai binaire sur un `XDG_CONFIG_HOME` temporaire (pty piloté par uv + pyte pour la console), sans téléphone ; corriger les écarts

---

## Dependencies & Execution Order

- Phase 1 → Phase 2 → histoires. T002 (amendement) précède tout code.
- Phase 2 : T003 → T004 ; T005 [P] ; T006 après T003 ; T007 indépendant de T005/T006 ; T008 après T003–T007.
- US1 (Phase 3) dépend de la Phase 2 ; T009, T011 et T014 en parallèle, T010 après T009 (même fichier) ; T012 après T009–T011 ; T013 après T012 ; T015 en dernier.
- US2 dépend de US1 (générateur, commande). US3 dépend de US1 (API de la démo) et de T004.
- US5 dépend de US1 ; T021 et T022 avant T023.
- US4 dépend de US1 ; peut se faire en parallèle de US2/US3/US5 (fichiers partagés : demo.go → séquentiel en pratique).
- Polish après toutes les histoires.

## Parallel Example: User Story 1

```text
T009 carnet fictif (demo.go, section carnet)
T011 générateur (demo_traffic.go)
T014 simulation visible web (api.go, web.go, web/ui/*)
```

## Implementation Strategy

1. **MVP** : Phases 1–3 → `bsms demo` montre un tableau de bord vivant, sans téléphone, avec
   garde-fous. Valider SC-001, SC-002, SC-004, SC-006.
2. US2 → tous les états (SC-003).
3. US3 et US5 → intégration et console.
4. US4 → réglages, puis Polish et quickstart réel, PR, release.
