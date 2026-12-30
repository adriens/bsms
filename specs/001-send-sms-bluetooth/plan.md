# Implementation Plan: Envoi de SMS depuis Linux via un téléphone appairé en Bluetooth

**Branch**: `001-send-sms-bluetooth` | **Date**: 2026-12-31 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `specs/001-send-sms-bluetooth/spec.md`

## Summary

`bsms` existe déjà (CLI Go, `flag` standard, BlueZ/obexd via D-Bus, profil Bluetooth MAP). Ce plan fait évoluer l'outil vers les exigences clarifiées : interface Cobra exécutée via Fang (aide/erreurs stylées, `--version`, complétion, man), couleurs Lip Gloss, options `--json` et `--verbose` (trace D-Bus), avertissement multi-SMS, options à n'importe quelle position, texte lu depuis un pipe quand il est omis, build orchestré par go-task, et publication par GoReleaser en releases GitHub immuables. La logique MAP/bMessage existante est conservée ; une petite interface « téléphone » est introduite pour tester la CLI sans Bluetooth.

## Technical Context

**Language/Version**: Go 1.27 (module `github.com/adriens/bsms`, `go 1.27.5`)

**Primary Dependencies**: `github.com/spf13/cobra` v1.10.2, `charm.land/fang/v2` v2.1.0, `charm.land/lipgloss/v2` v2.1.x, `github.com/godbus/dbus/v5` v5.2.4

**Storage**: N/A (fichier bMessage temporaire supprimé après envoi)

**Testing**: `go test` (tests unitaires table-driven + tests CLI avec téléphone simulé), lancé par `task test`

**Target Platform**: Linux avec BlueZ et `bluez-obexd` (bus système + bus de session D-Bus)

**Project Type**: CLI mono-binaire

**Performance Goals**: envoi accepté < 30 s (SC-001) ; validation des entrées sans aucun accès Bluetooth (SC-002)

**Constraints**: releases GitHub immuables (jamais modifiées ni supprimées) ; codes de sortie 0/1/2/3 stables ; stdout propre (aucune séquence ANSI) hors terminal, avec `NO_COLOR`, et pour `--json`/`--dry-run` ; aucun service réseau tiers

**Scale/Scope**: usage personnel, 1 destinataire par invocation, ~1 000 lignes de Go

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

`.specify/memory/constitution.md` est encore le modèle vierge : aucun principe ratifié, donc aucune porte bloquante. Contrôles de bon sens appliqués à la place :

- Simplicité : un seul package `main`, pas de couche superflue — ✅
- Testabilité : logique pure (numéro, texte, segments, bMessage, rendu JSON, codes de sortie) testable sans Bluetooth — ✅
- Interface texte : stdout = résultat, stderr = diagnostics/avertissements — ✅

Re-vérification post-design : ✅ inchangé (voir [research.md](./research.md), [contracts/](./contracts/)).

## Project Structure

### Documentation (this feature)

```text
specs/001-send-sms-bluetooth/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── cli.md
│   └── json-output.md
└── tasks.md             # /speckit-tasks
```

### Source Code (repository root)

```text
main.go            # point d'entrée : fang.Execute, mapping erreur → code de sortie
cli.go             # commandes Cobra (root, devices, check, send), options globales
output.go          # styles Lip Gloss, rendu humain/JSON, gestionnaire d'erreurs Fang
phone.go           # interface phone/session (abstraction testable de MAP)
obex.go            # implémentation D-Bus (BlueZ/obexd) + intercepteurs --verbose
bmessage.go        # normalisation numéro/texte, bMessage
segments.go        # estimation du nombre de segments SMS (GSM 7 bits / UCS-2)
*_test.go          # bmessage_test.go, segments_test.go, cli_test.go
Taskfile.yml       # build, test, lint, install, release:check, release:snapshot
.goreleaser.yaml   # binaires Linux, archives, checksums, changelog
.github/workflows/
├── ci.yml         # task lint test build sur push/PR
└── release.yml    # GoReleaser sur tag v*
README.md          # mis à jour (task, --json, --verbose, options)
```

**Structure Decision**: projet Go plat, package `main` unique à la racine (taille ~1 kLOC, binaire unique) ; pas de `cmd/`/`internal/` tant qu'aucun second binaire ou consommateur de bibliothèque n'existe.

## Complexity Tracking

Aucune violation à justifier.
