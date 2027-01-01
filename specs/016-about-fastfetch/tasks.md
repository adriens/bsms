# Tasks: `bsms about` façon fastfetch

**Input**: Design documents from `specs/016-about-fastfetch/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/cli.md, quickstart.md

**Tests**: demandés (principe IV ; SC-001 à SC-006 vérifiés automatiquement). On utilise des
bases temporaires, `fakePhone`/`simPhone`, des chemins système remplacés par des variables et
uniquement des données fictives (+6870000xx). Jamais de vrai téléphone, de vrai Bluetooth ni de
vrai bus D-Bus dans les tests.

## Format: `[ID] [P?] [Story] Description`

---

## Phase 1: Setup

- [ ] T001 Vérifier la base de départ : `task lint test` au vert sur la branche `016-about-fastfetch`

---

## Phase 2: Foundational (bloquant)

**Purpose**: l'instantané, ses parties et les petites factorisations dont dépendent toutes les
histoires.

- [ ] T002 [P] main.go : factoriser `storePath()` depuis `defaultStore` (`BSMS_DB`, sinon `~/.config/bsms/bsms.db`) sans changer le comportement (research.md R2)
- [ ] T003 [P] demo.go : factoriser `openReadOnly(path)` depuis `isDemoDB` : DSN `mode=ro`, `&immutable=1` s'il n'y a pas de `-wal`, `busy_timeout` 200 ms ; `isDemoDB` l'utilise (research.md R2)
- [ ] T004 about_snapshot.go : types `snapshot` (embarque `buildInfo` à la racine, research.md R10) et parties `sysPart`, `btPart`, `obexPart`, `dbusPart`, `phonePart`, `dbPart`, `queuePart`, `inboxPart`, `servePart`, `journalPart`, avec `available`/`reason` communs et les champs de data-model.md (`System.*`, `Bluetooth.*`, `Obex.*`, `DBus.*`, `Phone.*`, `Database.*`, `Queue.*`, `Inbox.*`, `Serve.*`, `Journal.*`) ; une partie indisponible ne sérialise que `available` et `reason` (data-model.md « Part (commun) ») ; les champs facultatifs sont en `omitempty`
- [ ] T005 about_snapshot.go : `collectSnapshot(ctx, deps)` : une goroutine par domaine sous un délai global de 800 ms ; une partie en retard devient `available:false, reason:"délai dépassé"` (research.md R1) ; `deps` regroupe les fonctions remplaçables en test (téléphone, chemins, `probeBuses`, exécution de binaires)

**Checkpoint**: `task lint test` au vert ; l'instantané se construit (parties vides), `about` est inchangé.

---

## Phase 3: User Story 1 - Voir l'état de bsms d'un coup d'œil (Priority: P1) 🎯 MVP

**Goal**: la présentation logo à gauche, lignes à droite, avec toutes les valeurs locales.

**Independent Test**: sur la démo (`bsms demo --no-traffic`), `bsms about` montre téléphone,
file, reçus, service et journal cohérents avec `devices`, `queue list`, `inbox list`, `events`.

### Tests (US1)

- [ ] T006 [P] [US1] about_snapshot_test.go : base temporaire remplie avec `openStore` (SMS fictifs en `pending`, `sending`, `rejected`, `expired`, reçus lus/non lus, événements `started`/`sent`), puis `collectSnapshot` : comptes de data-model.md `Queue.pending`, `Queue.dlq`, `Inbox.total`, `Inbox.unread`, `Inbox.enabled`, `Inbox.interval`, `Journal.events`, `Journal.last_seq`, `Journal.last_event`, `Journal.last_at`, `Database.schema`, `Database.current`, `Database.demo`, `Database.size` exacts ; le fichier de base est identique octet pour octet avant et après (FR-004)
- [ ] T007 [P] [US1] about_snapshot_test.go : système avec `osReleasePaths` remplacé (fichier fictif `PRETTY_NAME`) et sans fichier (data-model.md `System.distro` omis, `System.kernel` présent) ; BlueZ avec un faux `bluetoothd` (script qui affiche `5.85`) et sans binaire (data-model.md `Bluetooth.version` omis)
- [ ] T008 [P] [US1] about_snapshot_test.go : `probeBuses` remplacé : obexd actif, démarrable à la demande, absent, pas de bus de session (data-model.md `Obex.running`, `Obex.activatable`) ; démon `dbus-daemon` avec un faux binaire de version, démon inconnu (data-model.md `DBus.system_bus`, `DBus.session_bus`, `DBus.daemon`, `DBus.version`) ; `DBus.godbus` lu depuis des `debug.BuildInfo` fictives
- [ ] T009 [P] [US1] about_snapshot_test.go : service : verrou `serve` tenu par le test (flock partagé) → data-model.md `Serve.running` vrai, `Serve.port` et `Serve.since` depuis le dernier `started` ; verrou présent mais non tenu → `Serve.running` faux, `since` depuis le dernier `stopped` (FR-012)
- [ ] T010 [P] [US1] about_test.go : rendu sur 80, 60, 200 et 40 colonnes avec un instantané fictif complet : ordre des lignes de contracts/cli.md (en-tête, bsms, système, bluetooth, obex, d-bus, godbus, téléphone, base, file, reçus, service, journal, licence, liens, palette), aucune ligne plus large que le terminal (largeur d'affichage, SC-004), « … » sur une valeur trop longue, logo compact et lignes dessous sous 60 colonnes

### Implementation (US1)

- [ ] T011 [P] [US1] about_snapshot.go : partie système : `/etc/os-release` puis `/usr/lib/os-release` (`PRETTY_NAME`), `syscall.Uname`, `os.Hostname`, `os/user.Current()` sinon `$USER` ; chemins en variable (research.md R5 ; data-model.md `System.user`, `System.host`, `System.distro`, `System.kernel`)
- [ ] T012 [P] [US1] about_snapshot.go : version BlueZ : `/usr/libexec/bluetooth/bluetoothd`, `/usr/lib/bluetooth/bluetoothd`, puis `PATH`, `--version` avec délai 300 ms (research.md R4 ; data-model.md `Bluetooth.version`)
- [ ] T013 [US1] obex.go, demo_phone.go, cli_test.go : méthode facultative `bluetoothInfo(ctx) (btInfo, error)` : pour `dbusPhone`, un seul `GetManagedObjects` qui donne Adapter1 (nom, `Powered`), les appareils MAP (même filtre que `Devices`) avec `Connected`, et `Battery1.Percentage` s'il existe ; `simPhone` rend un adaptateur et un téléphone fictifs ; `fakePhone` est configurable (research.md R3 ; data-model.md `Bluetooth.adapter`, `Bluetooth.powered`, `Phone.name`, `Phone.address`, `Phone.connected`, `Phone.battery`)
- [ ] T014 [US1] about_snapshot.go : parties Bluetooth et téléphone via `bluetoothInfo` (assertion de type ; absente → indisponible) ; téléphone retenu comme `pickDevice` : `--device`/`BSMS_DEVICE`, sinon l'unique appareil compatible, sinon indisponible avec leur nombre (data-model.md `Phone.others`, `Phone.selected_by`)
- [ ] T015 [US1] about_snapshot.go : `probeBuses(ctx)` (variable) : connexion séparée aux bus système et de session ; `NameHasOwner`/`ListActivatableNames` pour `org.bluez.obex` ; `GetConnectionUnixProcessID("org.freedesktop.DBus")`, `/proc/<pid>/comm`, `/usr/bin/<comm> --version` (300 ms) ; godbus via `debug.ReadBuildInfo().Deps` (research.md R4b ; data-model.md `Obex.*`, `DBus.*`)
- [ ] T016 [US1] about_snapshot.go : partie base et comptes en un passage en lecture seule via `storePath` et `openReadOnly` : taille (fichier + `-wal`), `schema_version`, `current` contre `len(migrations)`, réglage `demo`, comptes file (`pending`+`sending`, `dlqStates`), reçus (`read_at IS NULL`, réglages `inbox.enabled`/`inbox.interval` via `getSetting`), journal (count, max `seq`, dernier nom et date) ; tables testées dans `sqlite_master` pour les vieux schémas (research.md R2 ; data-model.md `Database.*`, `Queue.*`, `Inbox.*`, `Journal.*`)
- [ ] T017 [US1] about_snapshot.go : partie service : `readServeState` (flock partagé non bloquant) pour `running`/`port`, `since` depuis le dernier `started`/`stopped` du journal ; jamais de connexion au port (research.md R6 ; data-model.md `Serve.running`, `Serve.port`, `Serve.since`)
- [ ] T018 [US1] about.go : grand logo ᛒ (~12 lignes, `#0082FC`) avec « bsms » en dégradé dessous (`gradient`), logo compact existant sous 60 colonnes (research.md R8)
- [ ] T019 [US1] about.go : `renderAbout(snap, width, display, color)` : en-tête `utilisateur@machine` souligné, lignes `clé  valeur` alignées de contracts/cli.md (valeurs et conseils), chemin de base avec `~`, durées en français, troncature « … » à la largeur, `lipgloss.JoinHorizontal`, palette (research.md R7)
- [ ] T020 [US1] about.go : `newAboutCmd` réécrite : largeur via `term.GetSize` (80 hors terminal) ; animation `aboutAnim` pilotée par l'instantané : au moins 300 ms, fin dès que l'instantané est prêt, une touche passe, 1 s au plus ; pas d'animation ni de couleur hors terminal, avec `TERM=dumb` ou `NO_COLOR` (research.md R9) ; l'ancienne `aboutCard` est supprimée ; `versionText`/`newVersionCmd` inchangés (FR-013)

**Checkpoint**: `bsms about` affiche la présentation complète sur la démo.

---

## Phase 4: User Story 2 - Toujours une réponse, même quand rien n'est prêt (Priority: P1)

**Goal**: code 0, moins d'une seconde, aucun fichier créé, quoi qu'il manque.

**Independent Test**: `HOME` vide, `DBUS_SYSTEM_BUS_ADDRESS` invalide : présentation en < 1 s, code 0, aucun fichier.

- [ ] T021 [P] [US2] about_snapshot_test.go : base absente → `database`, `queue`, `inbox`, `serve`, `journal` indisponibles avec « pas encore de base » et aucun fichier créé (ni `-wal`, ni `-shm`, ni dossier) (data-model.md « Invariants »)
- [ ] T022 [P] [US2] about_snapshot_test.go : base en version 4 (sans `inbox` ni `event`) créée à la main → `Database.current` faux, `Inbox.total` 0 et relève désactivée, `Journal.events` 0, schéma inchangé après lecture ; base en version 5 → `Journal.events` 0
- [ ] T023 [P] [US2] about_snapshot_test.go : `bluetoothInfo` et `probeBuses` qui bloquent jusqu'à l'annulation → instantané rendu en moins de 900 ms avec « délai dépassé » pour ces parties ; téléphone sans `bluetoothInfo` → indisponible (SC-001)
- [ ] T024 [P] [US2] about_snapshot_test.go : transaction d'écriture ouverte sur la base pendant la collecte (envoi simulé) → comptes lus sans attendre la fin de la transaction, et la transaction se termine normalement (US2 §3)
- [ ] T025 [US2] about_test.go : `bsms about` via `testEnv.run` sans base et sans téléphone → code 0, lignes avec les conseils de contracts/cli.md (« pas encore de base », « aucun téléphone appairé : voir bsms devices », « absent : installe bluez-obexd (aucun envoi possible) »)
- [ ] T026 [US2] about_snapshot.go, about.go : ajuster les raisons et les conseils jusqu'à ce que T021–T025 passent

**Checkpoint**: la commande répond toujours, rapidement et sans rien écrire.

---

## Phase 5: User Story 3 - Sortie pour les scripts et les tickets (Priority: P2)

**Goal**: JSON rétrocompatible avec une section par domaine ; texte sans échappement hors terminal.

**Independent Test**: `bsms about --json | jq .version` identique à avant ; `bsms about | cat` sans `\x1b`.

- [ ] T027 [P] [US3] about_test.go : `--json` : tous les champs actuels de `buildInfo` gardent nom et valeur (comparaison avec `currentBuild()`), les sections `system`, `bluetooth`, `obex`, `dbus`, `phone`, `database`, `queue`, `inbox`, `serve`, `journal` sont toujours présentes, ainsi que `license` = `AGPL-3.0-only` à la racine ; une partie indisponible n'a que `available` et `reason` (SC-005 ; data-model.md « Part (commun) »)
- [ ] T028 [P] [US3] about_test.go : sortie texte hors terminal : aucune séquence `\x1b`, pas de palette, logo et lignes côte à côte sur 80 colonnes ; `bsms version` inchangé (FR-013)
- [ ] T029 [US3] about.go : `--json` sérialise l'instantané sans animation ni collecte d'affichage (research.md R10)

---

## Phase 6: User Story 4 - Confidentialité respectée (Priority: P2)

**Goal**: `--mask` masque l'affichage ; aucune donnée de SMS, jamais.

**Independent Test**: `bsms about --mask` ne contient ni nom ni adresse de téléphone, ni utilisateur, ni machine ; JSON complet.

- [ ] T030 [P] [US4] about_test.go : `--mask` et `BSMS_MASK=1` → en-tête `•••@•••`, `téléphone masqué`, adresse masquée par `display.mac`, ligne `affichage masqué (--mask / BSMS_MASK)` ; `--mask --json` complet avec `masked: true` (data-model.md `Phone.name`, `Phone.address`, `System.user`, `System.host` ; research.md R11)
- [ ] T031 [P] [US4] about_test.go : base avec SMS et reçus fictifs (+6870000xx, textes marqueurs) et contacts → ni numéro, ni texte, ni nom de contact dans la sortie texte ni dans le JSON, avec et sans `--mask` (FR-011, SC-006)
- [ ] T032 [US4] about.go : masquage à l'affichage via `app.show()` jusqu'à ce que T030–T031 passent

---

## Phase 7: Polish & Cross-Cutting

- [ ] T033 [P] about.go (`newAboutCmd`) : aide qui liste les informations et rappelle que la commande ne contacte ni le téléphone ni le réseau (FR-014, contracts/cli.md « Aide »)
- [ ] T034 [P] README.md : section about mise à jour (présentation, lignes, `--json`, `--mask`) (FR-014)
- [ ] T035 `task lint test`, `go test -race ./...`, `CGO_ENABLED=0 go build` au vert
- [ ] T036 Dérouler quickstart.md (scénarios 1 à 6) sur la démo avec des données fictives, sans vrai envoi

---

## Dependencies & Execution Order

- Phase 1 → Phase 2 → US1 (MVP) → US2 → US3 → US4 → Polish.
- US2, US3 et US4 réutilisent la collecte et le rendu de US1 ; leurs tests sont indépendants.
- Dans US1 : T006–T010 (tests) avant T011–T020 ; T013 avant T014 ; T016 avant T017 (même passage
  en lecture seule) ; T018 et T019 avant T020.
- Fichiers partagés : about_snapshot.go (T004–T005, T011–T017, T026) et about.go (T018–T020,
  T026, T029, T032, T033) sont modifiés séquentiellement.

## Parallel Example: User Story 1

```text
T006, T007, T008, T009 (about_snapshot_test.go, cas distincts) et T010 (about_test.go) ensemble ;
puis T011 et T012 en parallèle, avant T013 (obex.go, demo_phone.go, cli_test.go).
```

## Implementation Strategy

1. MVP : Phases 1–3. `bsms about` affiche la présentation complète ; arrêt et validation sur la
   démo.
2. US2 rend la commande robuste (machine neuve, Bluetooth absent, base verrouillée).
3. US3 puis US4 : JSON rétrocompatible et confidentialité.
4. Polish : aide, README, suite complète, quickstart ; PR, puis release v0.20.0 sur « go ».
