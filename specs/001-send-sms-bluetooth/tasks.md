---

description: "Task list for bsms: Cobra/Fang CLI, Lip Gloss, --json, --verbose, pipe, go-task, GoReleaser"
---

# Tasks: Envoi de SMS depuis Linux via un téléphone appairé en Bluetooth

**Input**: Design documents from `specs/001-send-sms-bluetooth/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/cli.md, contracts/json-output.md, quickstart.md

**Tests**: Inclus de façon ciblée : le plan (research.md R8) prévoit des tests CLI avec téléphone simulé et le dépôt a déjà des tests unitaires (`bmessage_test.go`). Aucun test Bluetooth réel automatisé.

**Organization**: Tasks grouped by user story; projet Go plat, package `main` à la racine (voir plan.md « Structure Decision »).

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: US1 = envoyer un SMS, US2 = vérifier l'accès, US3 = lister les téléphones

---

## Phase 1: Setup (Shared Infrastructure)

**Purpose**: dépendances et outillage de build

- [X] T001 Ajouter les dépendances `github.com/spf13/cobra@v1.10.2`, `charm.land/fang/v2@v2.1.0`, `charm.land/lipgloss/v2@latest`, `github.com/charmbracelet/x/term` puis `go mod tidy` dans go.mod / go.sum (research.md R1, R2b, R3)
- [X] T002 [P] Créer Taskfile.yml (version 3) avec les tâches `build` (`-o bin/bsms`, ldflags `-s -w -X main.version={{.VERSION}}`, `VERSION` = `git describe --tags --always --dirty`), `test`, `lint` (`go vet ./...` + échec si `gofmt -l .` non vide), `install`, `release:check`, `release:snapshot` et `default` → lint, test, build (research.md R7, R7b)
- [X] T003 [P] Ajouter `bin/` et `dist/` à .gitignore

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: socle CLI commun à toutes les commandes (Cobra/Fang, codes de sortie, sortie colorée/JSON, abstraction téléphone, trace D-Bus)

**⚠️ CRITICAL**: No user story work can begin until this phase is complete

- [X] T004 [P] Créer phone.go : interfaces `phone` (`Devices(ctx) ([]device, error)`, `Open(ctx, addr) (session, error)`) et `session` (`Folders(ctx)`, `Send(ctx, number, text) error`, `Close()`), type `device` déplacé depuis obex.go avec tags JSON `address`, `name`, `connected` (data-model.md Device.address, Device.name, Device.connected ; research.md R8)
- [X] T005 [P] Adapter obex.go : type `dbusPhone{verbose io.Writer}` implémentant `phone` ; `mapSession` implémente `session` ; si `verbose` non nil, connexions système/session créées avec `dbus.WithOutgoingInterceptor`/`dbus.WithIncomingInterceptor` écrivant `→`/`←` type, chemin, interface.membre, corps sur `verbose` (research.md R5, FR-012) ; conserver `errUnknown` et le tri par adresse (data-model.md Device.address)
- [X] T006 [P] Créer output.go : styles Lip Gloss (succès, avertissement, erreur, connecté, déconnecté) dérivés de `fang.DefaultColorScheme` ; helpers `printHuman(w, style, text)` via `lipgloss.Fprintln` (dégradation auto TTY/`NO_COLOR`), `printJSON(w, v)` (`encoding/json`, un objet + `\n`) ; `stepf(w, format, …)` pour les étapes `--verbose` sans style (FR-012, FR-014 ; research.md R3, R4)
- [X] T007 Dans output.go, struct `options` partagée (`json`, `verbose`, `device`, `timeout`) lue par le gestionnaire d'erreurs ; fonction `wantsJSON(args)` qui détecte `--json` dans les arguments bruts avant `--` (pour que les erreurs d'analyse d'options, ex. `send --bogus --json`, sortent aussi en JSON) ; types d'erreur `usageError{err}` (code 2) et helper `exitCode(err) int` (nil→0, usageError→2, `errUnknown`→3, sinon 1) ; gestionnaire `fang.ErrorHandler` qui, en mode `--json`, écrit `{"error":…,"code":N[, "result":"unknown"|"refused"]}` sur stdout et rien sur stderr, sinon délègue à `fang.DefaultErrorHandler` (contracts/json-output.md « Erreur » ; data-model.md SendResult ; FR-007)
- [X] T008 Créer cli.go : `newRootCmd(newPhone func(verbose io.Writer) phone, opts *options, stdin io.Reader, stdout, stderr io.Writer) *cobra.Command` ; le téléphone est construit paresseusement dans `PersistentPreRunE`, après lecture des options, avec `stderr` si `--verbose` sinon nil (jamais avant l'analyse des options) ; options liées à `opts` : options persistantes `--device` (défaut `$BSMS_DEVICE`), `--timeout` (30s), `--json`, `--verbose` (sans forme courte, `-v` réservé à `--version`) ; `PersistentPreRunE` appliquant le délai au contexte ; `SetFlagErrorFunc` → `usageError` ; `RunE` racine : aide + `usageError` (bsms seul ou commande inconnue, `Args` enveloppant `cobra.ArbitraryArgs`) ; options intercalées et `--` (contracts/cli.md ; research.md R1, R2 ; FR-001, FR-006, FR-013)
- [X] T009 Dans cli.go, `pickDevice(ctx, p, addr)` : `--device` > `BSMS_DEVICE` > unique téléphone compatible, sinon erreur « N téléphones compatibles : précise --device » ; ligne d'étape `--verbose` « téléphone choisi » (data-model.md Device.address ; FR-003)
- [X] T010 Réécrire main.go : `var version string` ; `opts := &options{json: wantsJSON(os.Args[1:])}` ; `fang.Execute(ctx, newRootCmd(func(w io.Writer) phone { return dbusPhone{verbose: w} }, opts, os.Stdin, os.Stdout, os.Stderr), fang.WithVersion(version) si non vide, fang.WithErrorHandler(jsonAwareHandler(opts)), fang.WithNotifySignal(os.Interrupt))` puis `os.Exit(exitCode(err))` ; supprimer l'ancien `run`/`usage`/`flag` (research.md R1, R7)
- [X] T011 [P] Créer cli_test.go : faux `phone`/`session` configurables (liste d'appareils, dossiers, résultat d'envoi, erreurs) et helper `runCLI(args, stdin) (stdout, stderr string, code int)` utilisant `newRootCmd` (fabrique renvoyant le faux téléphone et enregistrant le writer `verbose` reçu) + `exitCode` ; tests : `bsms` seul → 2, commande inconnue → 2, option inconnue → 2, `--json` sur erreur d'usage, y compris `send --bogus --json` → JSON `code:2` sur stdout et stderr vide ; `--verbose` → fabrique appelée avec stderr, sinon nil (contracts/cli.md « Codes de sortie »)

**Checkpoint**: `task lint test build` passe ; `bin/bsms --help`, `--version`, `completion bash` fonctionnent.

---

## Phase 3: User Story 1 - Envoyer un SMS (Priority: P1) 🎯 MVP

**Goal**: `bsms send` envoie un SMS (argument ou pipe), avec `--dry-run`, `--json`, `--verbose`, avertissement multi-SMS et codes 0/1/2/3.

**Independent Test**: `uptime | bin/bsms send --dry-run +687123456` affiche le bMessage ; avec un téléphone, `bin/bsms send +687XXXXXX "hello"` → « accepté par le téléphone », code 0.

### Tests for User Story 1

- [X] T012 [P] [US1] Créer segments_test.go : 160 car. GSM → 1 segment, 161 → 2, 306 → 2, 307 → 3 ; caractère d'extension (`€`, `{`) compté 2 ; texte avec `é` hors GSM (ou emoji) → `ucs2`, 70 → 1, 71 → 2, emoji = 2 unités (data-model.md Message.encoding, Message.segments)
- [X] T013 [P] [US1] Compléter cli_test.go pour `send` : texte en argument → appel `Send` avec numéro/texte normalisés, code 0 ; options après les arguments acceptées ; `--` avant un texte commençant par `-` ; texte omis + stdin non terminal (pipe simulé) → contenu envoyé ; texte `-` → stdin ; texte omis + stdin terminal → code 2 sans lecture ; stdin vide → « texte vide », code 2, aucun `Open` ; numéro invalide → code 2, aucun `Open` ; `Send` → `errUnknown` → code 3 ; transfert refusé → code 1 ; `--dry-run` → bMessage sur stdout, aucun `Open` ; `--json` succès/dry-run conformes à contracts/json-output.md ; texte de 2 SMS → avertissement sur stderr ; texte de 4 SMS → « texte trop long », code 2, aucun `Open` (data-model.md Message.number, Message.text ; SendResult)

### Implementation for User Story 1

- [X] T014 [P] [US1] Créer segments.go : `smsSegments(text string) (encoding string, n int)` selon research.md R6 (table GSM 03.38 de base + extension, sinon UCS-2 en unités UTF-16 ; 160/153 et 70/67) (data-model.md Message.encoding, Message.segments ; FR-010)
- [X] T015 [US1] Dans cli.go, commande `send <numéro> [texte|-]` (`Args` : `cobra.RangeArgs(1, 2)` enveloppé en `usageError`) et option locale `--dry-run` ; lecture du texte : `-` → `io.ReadAll(stdin)`, omis → stdin si `!term.IsTerminal(fd)` (stdin injecté ; un `io.Reader` non-`*os.File` est traité comme pipe) sinon `usageError` (FR-005 ; research.md R2b ; data-model.md Message.text)
- [X] T016 [US1] Dans cli.go (send), valider via `normalizeNumber`/`normalizeText` de bmessage.go en enveloppant leurs erreurs en `usageError` avant tout accès au téléphone (data-model.md Message.number, Message.text ; FR-004, SC-002)
- [X] T017 [US1] Dans cli.go (send), calcul `smsSegments` avant tout accès au téléphone ; si > 3, `usageError` « texte trop long : N SMS (maximum 3) » ; si 2 ou 3, avertissement stylé sur stderr « avertissement : texte de N SMS (encodage), découpé par le téléphone » ; `--dry-run` → bMessage brut sur stdout (ou JSON `dry_run`) sans `pickDevice` (FR-010 ; contracts/cli.md ; contracts/json-output.md « send --dry-run »)
- [X] T018 [US1] Dans cli.go (send), envoi réel : `pickDevice` → `Open` → `Send` → `Close` ; étapes `--verbose` (session ouverte, transfert, statut) ; succès → ligne stylée « accepté par le téléphone pour N (livraison non garantie) » ou JSON `{"result":"accepted",…}` ; refus → erreur JSON `result:"refused"` code 1 ; `errUnknown` → code 3 ; en `--json`, ces erreurs portent `device`, `number`, `encoding`, `segments` (contracts/json-output.md « Erreur ») (data-model.md SendResult ; FR-007, FR-008, SC-003)
- [X] T019 [US1] Dans obex.go, `mapSession.Send` : émettre les étapes de transfert (`queued`/`active`/`complete`/`error`) sur le writer `--verbose` et renvoyer une erreur typée `errRefused` pour l'état `error` (data-model.md SendResult)

**Checkpoint**: `task test` vert ; scénarios « sans téléphone » de quickstart.md OK pour `send`.

---

## Phase 4: User Story 2 - Vérifier l'accès (Priority: P2)

**Goal**: `bsms check` confirme l'accès aux messages et liste les dossiers.

**Independent Test**: `bin/bsms check` → « accès aux messages OK (dossiers : …) », code 0 ; `--json` → `{"device":…,"folders":[…]}`.

- [X] T020 [P] [US2] Compléter cli_test.go pour `check` : succès humain et JSON ; aucun téléphone → code 1 ; deux téléphones sans `--device` → code 1 ; `Open` en échec → code 1 ; argument en trop → code 2 (contracts/json-output.md « check »)
- [X] T021 [US2] Dans cli.go, commande `check` (`Args` : `cobra.NoArgs` → `usageError`) : `pickDevice` → `Open` → `Folders` → `Close` ; sortie stylée succès ou JSON ; étapes `--verbose` (FR-001, FR-012, FR-014)

**Checkpoint**: US1 et US2 fonctionnent indépendamment.

---

## Phase 5: User Story 3 - Lister les téléphones compatibles (Priority: P3)

**Goal**: `bsms devices` liste adresse, nom et état de connexion.

**Independent Test**: `bin/bsms devices` liste le téléphone ; `--json` → `{"devices":[…]}` ; hors TTY, aucune séquence ANSI.

- [X] T022 [P] [US3] Compléter cli_test.go pour `devices` : liste triée par adresse (TSV adresse, nom, état) ; aucun appareil → erreur code 1 (`devices: []` non émis, erreur JSON en `--json`) ; JSON conforme ; stdout non-TTY sans `\x1b[` (data-model.md Device.address, Device.name, Device.connected ; contracts/json-output.md « devices »)
- [X] T023 [US3] Dans cli.go, commande `devices` (`Args` : `cobra.NoArgs` → `usageError`) : `p.Devices` ; erreur « aucun téléphone appairé compatible » si vide ; sortie TSV avec état stylé (connecté/déconnecté) ou JSON (FR-014)

**Checkpoint**: toutes les user stories fonctionnent indépendamment.

---

## Phase 6: Polish & Cross-Cutting Concerns (release, CI, docs)

**Purpose**: publication GoReleaser en releases immuables, CI, documentation

- [X] T024 [P] Créer .goreleaser.yaml (version 2) : build `CGO_ENABLED=0`, `goos: [linux]`, `goarch: [amd64, arm64, arm]`, `goarm: ["7"]`, `-trimpath`, ldflags `-s -w -X main.version={{.Version}}` ; archive tar.gz incluant README.md ; checksum SHA-256 ; changelog git ; `release.prerelease: auto` — **sans** `draft: true`, `replace_existing_artifacts`, `replace_existing_draft` (research.md R7b ; SC-004, SC-005)
- [X] T025 [P] Créer .github/workflows/release.yml : déclencheur `push` tags `v*` ; `permissions: contents: write` ; `actions/checkout@v7` (`fetch-depth: 0`), `actions/setup-go@v7` (`go-version-file: go.mod`), `go-task/setup-task@v2` puis `task test`, `goreleaser/goreleaser-action@v7` (`distribution: goreleaser`, `version: "~> v2"`, `args: release --clean`, `GITHUB_TOKEN`) (research.md R7b)
- [X] T026 [P] Créer .github/workflows/ci.yml : sur `push`/`pull_request`, checkout, setup-go (`go.mod`), setup-task, `task lint test build`, `task release:check` (via goreleaser-action `args: check`)
- [X] T027 Activer les releases immuables du dépôt : `gh api -X PUT repos/adriens/bsms/immutable-releases` puis vérifier `gh api repos/adriens/bsms/immutable-releases` → `enabled: true` (ne jamais supprimer ni modifier une release existante)
- [X] T028 [P] Mettre à jour README.md : section « Appairer le téléphone » (installer `bluez` + `bluez-obexd` et vérifier `systemctl --user status obex` ; `bluetoothctl` : `power on`, `agent on`, `default-agent`, `scan on`, `pair`/`trust`/`connect <MAC>`, `scan off`, confirmation du code ; Android : Réglages → Bluetooth → PC → activer « Accès aux messages » et accepter la demande au premier `bsms check` ; vérification `bsms devices` puis `bsms check` ; dépannage : téléphone absent de `devices` → désappairer/réappairer, `check` en échec → autorisation ou obexd, `journalctl --user -u obex -f`) ; installation (`task install`, releases GitHub immuables), commandes (`send` avec pipe `cmd | bsms send <numéro>`, options à n'importe quelle position, `--`, `--json`, `--verbose`, `--version`, `completion`), couleurs et `NO_COLOR`, codes de sortie, publication (`git tag vX.Y.Z && git push origin vX.Y.Z`, correction = nouvelle version)
- [X] T029 Lancer `task` puis `task release:check` et `task release:snapshot` ; vérifier les 3 archives + checksums dans dist/
- [X] T030 Dérouler les scénarios de specs/001-send-sms-bluetooth/quickstart.md (sans téléphone ; puis avec téléphone si disponible) et corriger les écarts

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: aucune dépendance
- **Foundational (Phase 2)**: dépend de T001 ; bloque toutes les user stories
- **US1 / US2 / US3 (Phases 3–5)**: dépendent de la Phase 2 ; indépendantes entre elles (toutes touchent cli.go → à séquencer si un seul développeur)
- **Polish (Phase 6)**: T024–T026, T028 peuvent démarrer après la Phase 1 ; T027 avant le premier tag ; T029–T030 après les user stories

### Within Phase 2

- T004 → T005 (obex.go implémente l'interface) ; T006 → T007 (struct `options`) ; T004 + T007 → T008 → T009 → T010 ; T011 après T008

### Within Each User Story

- Tests (T012, T013 / T020 / T022) écrits d'abord et en échec
- US1 : T014 → T015 → T016 → T017 → T018 ; T019 en parallèle de T015–T017 (obex.go)

### Parallel Opportunities

- Phase 1 : T002, T003
- Phase 2 : T004, T006 en parallèle ; T005 en parallèle de T006/T007
- US1 : T012, T013, T014 en parallèle ; T019 en parallèle des tâches cli.go
- Phase 6 : T024, T025, T026, T028 en parallèle

---

## Parallel Example: User Story 1

```bash
Task: "T012 Créer segments_test.go"
Task: "T013 Compléter cli_test.go pour send"
Task: "T014 Créer segments.go"
Task: "T019 Étapes de transfert et errRefused dans obex.go"
```

---

## Implementation Strategy

### MVP First (User Story 1 Only)

1. Phase 1 + Phase 2 (socle Cobra/Fang, codes de sortie, JSON, couleurs, trace)
2. Phase 3 (send, pipe, dry-run, avertissement multi-SMS)
3. **STOP and VALIDATE** : `task test` + scénarios `send` de quickstart.md

### Incremental Delivery

1. Socle → US1 (MVP) → US2 (`check`) → US3 (`devices`)
2. Phase 6 : GoReleaser + CI + releases immuables, puis premier tag `v0.2.0`
3. Une release publiée n'est jamais modifiée ni supprimée : toute correction = nouvelle version

---

## Notes

- [P] = fichiers différents, sans dépendance sur une tâche inachevée
- Toutes les commandes Python éventuelles passent par `uv run`
- Commit après chaque tâche ou groupe logique
