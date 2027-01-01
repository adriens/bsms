# Implementation Plan: Envoi à soi-même (`bsms send "texte"`)

**Branch**: `021-send-self` | **Date**: 2027-01-01 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `specs/021-send-self/spec.md`

## Summary

`bsms send "texte"` envoie au numéro `phone.number` quand l'unique argument, au terminal, n'est
ni un numéro ni un alias connu. La commande réécrit alors ses arguments en
`<phone.number> "texte"` avant tout le reste : file, essai à blanc, JSON, codes et historique
sont ceux d'un envoi à ce numéro. Une ligne `→ à toi-même (<numéro>)` l'annonce sur stderr.
La fin de `setup` propose la forme courte. Aucune dépendance, aucune migration.

## Technical Context

**Language/Version**: Go 1.27 (module `github.com/adriens/bsms`), `CGO_ENABLED=0`

**Primary Dependencies**: existantes uniquement (cobra, lipgloss v2, `nyaruka/phonenumbers` via
`formatNumber`).

**Storage**: base SQLite existante, lue seulement (`setting` pour `phone.number`, contacts et
groupes pour l'alias) ; jamais créée par la vérification (FR-006). Aucune migration.

**Testing**: `go test` avec le faux téléphone ; l'entrée standard « terminal » devient
remplaçable dans les tests (R3). Aucun SMS réel.

**Target Platform**: Linux (amd64, arm64, armv7).

**Project Type**: CLI Go, un seul paquet `main` à la racine.

**Performance Goals**: sans objet (une lecture de réglage et d'alias en plus).

**Constraints**:
- comportement inchangé pour toute autre forme d'appel (FR-002, SC-002) ;
- ligne d'annonce avant l'envoi, hors `--json` (FR-003, constitution III) ;
- pas de base créée pour vérifier un alias (FR-006).

**Scale/Scope**: `cli.go` (résolution avant `readText`, message d'erreur), `setup.go`
(suggestion), `cli_test.go`, `setup_test.go`, README, aide de send.

## Constitution Check

| Principe | Vérification | État |
|---|---|---|
| I. Local et Bluetooth uniquement | aucun nouveau canal | ✓ |
| II. Données personnelles | le numéro de l'utilisateur s'affiche dans son terminal (masqué avec `--mask`), jamais dans un journal ; numéros fictifs dans les tests | ✓ |
| III. Envoi sûr | destinataire non ambigu : `phone.number`, validé comme un numéro tapé ; numéro affiché avant l'envoi ; forme courte seulement si l'argument n'est ni numéro ni alias (un alias connu reste toujours destinataire) | ✓ |
| IV. Tests sans effet réel | faux téléphone ; stdin terminal simulé | ✓ |
| V. CLI simple et stable | formes existantes, JSON et codes inchangés ; erreur « texte manquant » complétée d'une consigne, code 2 conservé | ✓ |
| VI. Envoi dès que possible | même chemin que l'envoi à un numéro (direct ou `--queue`) | ✓ |
| Qualité | cycle Spec Kit, gofmt/vet/test, README et aide dans le même changement | ✓ |

Réévaluation après conception : aucun écart. Un alias mal tapé part vers soi-même : choix de
l'utilisateur (spec, Clarifications), annoncé par la ligne `→ à toi-même`.

## Project Structure

### Documentation (this feature)

```text
specs/021-send-self/
├── spec.md
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/cli.md
├── checklists/requirements.md
└── tasks.md            # /speckit-tasks
```

### Source Code (repository root)

```text
cli.go          # selfTarget (R1-R2) avant readText ; ligne → à toi-même (R4) ; consigne dans « texte manquant » (R5) ; aide et exemples
output.go       # stdinTerminal remplaçable (R3)
setup.go        # writeSetupNext : bsms send "Test appairage bsms" si phone.number réglé (R6)
cli_test.go     # forme courte (direct, --queue, --dry-run, --json, --mask), formes inchangées, sans phone.number, sans base
setup_test.go   # suggestion courte
README.md       # section bsms send
```

**Structure Decision**: pas de nouveau fichier ; la règle vit à côté de `readText` dans `cli.go`.

## Complexity Tracking

Aucune violation à justifier.
