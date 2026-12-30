# Research: bsms — Cobra, Fang, Lip Gloss, go-task

## R1 — Cobra + Fang et codes de sortie

- **Decision**: racine Cobra passée à `fang.Execute(ctx, root, fang.WithVersion(version), fang.WithErrorHandler(h))`. `main` inspecte l'erreur retournée : `usageError` → 2, `errUnknown` → 3, autre → 1, nil → 0. Les erreurs d'usage sont produites en enveloppant : `root.SetFlagErrorFunc` (option inconnue/valeur invalide), les validateurs `Args` (`cobra.RangeArgs(1, 2)` pour `send`, `cobra.NoArgs` ailleurs) et un `RunE` sur la racine qui affiche l'aide et renvoie `usageError` quand un argument ou rien n'est donné (commande inconnue ou `bsms` seul → code 2, comme aujourd'hui).
- **Rationale**: Fang force `SilenceUsage`/`SilenceErrors` et délègue l'affichage à l'`ErrorHandler`, puis renvoie l'erreur intacte : le typage Go (`errors.As/Is`) suffit pour les codes.
- **Alternatives considered**: `os.Exit` dans les commandes (non testable) ; analyse du texte d'erreur Cobra (fragile).

## R2 — Options à n'importe quelle position (FR-013)

- **Decision**: comportement par défaut de Cobra/pflag (`Flags().SetInterspersed(true)`), `--` termine les options. Options persistantes sur la racine : `--device` (défaut `$BSMS_DEVICE`), `--timeout` (30s), `--json`, `--verbose` ; `--dry-run` local à `send`.
- **Rationale**: aucune logique maison.
- **Alternatives considered**: aucune.
- **Note**: Fang réserve `-v` à `--version` ; `--verbose` n'a donc pas de forme courte.

## R2b — Texte depuis un pipe (FR-005)

- **Decision**: `send <numéro>` sans texte lit l'entrée standard si elle n'est pas un terminal (`term.IsTerminal(os.Stdin.Fd())` via `github.com/charmbracelet/x/term`, déjà tiré par Fang) ; `-` force la lecture. Lecture jusqu'à EOF avant toute connexion Bluetooth, puis normalisation habituelle (sauts de ligne finaux retirés, vide → code 2). L'entrée standard est injectée dans `newRootCmd` pour les tests.
- **Rationale**: idiome Unix `cmd | outil` ; refuser l'entrée terminal évite une commande qui semble bloquée.
- **Alternatives considered**: `-` obligatoire (actuel, moins naturel) ; option `--stdin` (verbeux).

## R3 — Couleurs (FR-014)

- **Decision**: styles `lipgloss.NewStyle()` dérivés de `fang.DefaultColorScheme` (succès, avertissement, erreur, connecté/déconnecté). Écriture via `lipgloss.Fprintln(w, …)` qui dégrade selon le profil de couleur détecté (TTY, `NO_COLOR`, `TERM=dumb`). En `--json`, `--dry-run` et pour la trace `--verbose`, écriture brute sans style.
- **Rationale**: même pile que Fang (`charm.land/lipgloss/v2`, `colorprofile`), aucune détection TTY maison.
- **Alternatives considered**: `fatih/color` (hors écosystème Charm, refusé par l'utilisateur).

## R4 — Sortie JSON (FR-011)

- **Decision**: `--json` produit **un unique objet JSON sur stdout** (succès comme erreur) ; l'`ErrorHandler` Fang écrit `{"error":…,"code":N}` sur stdout et rien sur stderr en mode JSON. Le mode JSON est connu du gestionnaire via une struct `options` partagée, pré-remplie par un repérage de `--json` dans les arguments bruts (avant `--`) pour couvrir les erreurs d'analyse d'options. Schémas : [contracts/json-output.md](./contracts/json-output.md). Encodage `encoding/json`, champs snake_case.
- **Rationale**: un seul flux à parser ; code de sortie inchangé pour les scripts.
- **Alternatives considered**: erreurs JSON sur stderr (deux flux à lire).

## R5 — Trace `--verbose` (FR-012)

- **Decision**: options de connexion godbus `dbus.WithOutgoingInterceptor` / `dbus.WithIncomingInterceptor` sur les bus système et session, qui écrivent chaque message (`→`/`←`, type, chemin, interface.membre, corps) sur stderr ; plus des lignes d'étape (`téléphone choisi`, `session ouverte`, `transfert …`, `statut …`).
- **Rationale**: API officielle de godbus v5.2, zéro impact quand désactivée.
- **Alternatives considered**: `dbus-monitor` externe (non intégré, droits).
- **Note**: la trace contient le numéro et le chemin du fichier temporaire, pas le texte (envoyé par fichier) — acceptable pour un usage local.

## R6 — Estimation des segments (FR-010)

- **Decision**: si tous les caractères appartiennent à l'alphabet GSM 03.38 (table de base = 1 septet, table d'extension `^{}\[~]|€` = 2), limites 160 / 153 par segment ; sinon UCS-2 : longueur en unités UTF-16 (emoji = 2), limites 70 / 67. `CRLF` compté comme 2 caractères (le texte normalisé est envoyé tel quel). Avertissement sur stderr si 2 ≤ segments ≤ 3 ; refus (`usageError`, code 2) si segments > 3, avant toute connexion.
- **Rationale**: règles standard 3GPP TS 23.038 ; « estimation » car le téléphone peut choisir un autre encodage.
- **Alternatives considered**: bibliothèque tierce (dépendance pour ~40 lignes).

## R7 — Version et build go-task

- **Decision**: `Taskfile.yml` (version 3) avec `build` (`go build -ldflags "-s -w -X main.version={{.VERSION}}" -o bin/bsms .`, `VERSION` = `git describe --tags --always --dirty`), `test` (`go test ./...`), `lint` (`go vet ./...` + `gofmt -l`), `install` (`go install -ldflags … .`), `release:check` (`goreleaser check`), `release:snapshot` (`goreleaser release --snapshot --clean`, local, sans publication), `default` → `lint` + `test` + `build`. `fang.WithVersion(version)` seulement si `version` non vide, sinon Fang lit `debug.BuildInfo`.
- **Rationale**: demandé par l'utilisateur ; `task` est déjà installé.
- **Alternatives considered**: Makefile.

## R7b — Releases GitHub avec GoReleaser, immuables

- **Decision**: `.goreleaser.yaml` (version 2) : `builds` `CGO_ENABLED=0`, `goos: linux`, `goarch: amd64, arm64, arm` (`goarm: 7`), `-trimpath`, `ldflags -s -w -X main.version={{.Version}}` ; `archives` tar.gz avec README ; `checksum` SHA-256 ; `changelog` depuis git. Section `release` : **pas** de `draft: true`, **pas** de `replace_existing_artifacts` ni `replace_existing_draft`, `prerelease: auto`. Workflow `.github/workflows/release.yml` sur `push` de tags `v*` : `actions/checkout@v7` (`fetch-depth: 0`), `actions/setup-go@v7` (`go-version-file: go.mod`), `goreleaser/goreleaser-action@v7` (`distribution: goreleaser`, `version: "~> v2"`, `args: release --clean`), permissions `contents: write`. Activation du réglage du dépôt : `gh api -X PUT repos/adriens/bsms/immutable-releases`.
- **Rationale**: GoReleaser v2 crée toujours la release en brouillon, téléverse les artefacts, puis la publie (`PublishRelease`) : compatible avec les releases immuables, qui verrouillent tag et fichiers à la publication. Son contrôle préalable échoue proprement si le tag est déjà publié et immuable (SC-005). GitHub ajoute une attestation de release à chaque publication immuable.
- **Alternatives considered**: `draft: true` + publication manuelle (étape humaine, contraire à SC-004) ; `gh release create` scripté (réinvente GoReleaser) ; nfpm deb/rpm (hors périmètre pour l'instant).
- **Règle d'exploitation**: une release ratée ou fautive n'est jamais supprimée ni modifiée ; on publie `vX.Y.Z+1`.

## R8 — Testabilité de la CLI

- **Decision**: interface `phone` (`Devices(ctx)`, `Open(ctx, addr) (session, error)`) et `session` (`Folders`, `Send`, `Close`) ; implémentation D-Bus dans `obex.go`, faux téléphone dans `cli_test.go`. La racine Cobra est construite par `newRootCmd(newPhone, opts, stdin, stdout, stderr)` : `newPhone(verbose io.Writer) phone` est appelée dans `PersistentPreRunE`, une fois `--verbose` connu (la trace D-Bus doit être branchée à la création des connexions).
- **Rationale**: tester codes de sortie, JSON, options et dry-run sans Bluetooth.
- **Alternatives considered**: tests d'intégration réels uniquement (non automatisables en CI).
