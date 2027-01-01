# Implementation Plan: Tout envoi passe par la file

**Branch**: `022-send-history` | **Date**: 2027-01-01 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `specs/022-send-history/spec.md`

## Summary

`bsms send` (hors `--dry-run`) suit toujours le chemin de `send --queue` : `enqueueAll` puis
`pollQueued` (passe immédiate, ou suivi de `serve`), sauf `--no-poll`. L'envoi direct
(`openSession` + `Send`, `sendGroup`) disparaît de `send`, avec ses types de sortie devenus
inutiles. `--priority`, `--ttl` et `--no-poll` ne demandent plus `--queue`, qui reste accepté.
Sans argument et avec l'entrée standard redirigée, `send` vise `phone.number` (extension de
`selfTarget`, 021). Sans argument au terminal : erreur d'usage en français. Aucune dépendance,
aucune migration.

## Technical Context

**Language/Version**: Go 1.27 (module `github.com/adriens/bsms`), `CGO_ENABLED=0`

**Primary Dependencies**: existantes uniquement (cobra, lipgloss v2).

**Storage**: base SQLite existante (tables `sms` et `event`), schéma inchangé ; créée au besoin
par `withStore`, comme `send --queue`.

**Testing**: `go test` avec le faux téléphone ; les tests d'envoi direct sont adaptés aux sorties
de la file (R6). Aucun SMS réel.

**Target Platform**: Linux (amd64, arm64, armv7).

**Project Type**: CLI Go, un seul paquet `main` à la racine.

**Performance Goals**: SC-002 : file vide, téléphone joignable : même délai qu'un envoi direct à
1 s près (une insertion SQLite + une passe d'un SMS).

**Constraints**:
- codes de sortie de la passe (0/4/1/3), jamais de renvoi d'un résultat inconnu (III) ;
- journal d'événements sans numéro ni texte (II) ;
- `--queue` accepté, sans effet supplémentaire (V).

**Scale/Scope**: `cli.go` (RunE de send, aide, suppression de `sendGroup`), `output.go` (types
d'erreur d'envoi direct), tests (`cli_test.go`, `queue_test.go`, `mask_test.go`,
`contacts_cli_test.go`, `events_cli_test.go`, `serve_test.go`, `demo_test.go`), README.

## Constitution Check

| Principe | Vérification | État |
|---|---|---|
| I. Local et Bluetooth uniquement | aucun nouveau canal | ✓ |
| II. Données personnelles | numéro et texte en base locale comme `--queue` ; événements sans numéro ni texte (inchangé) ; numéros fictifs dans les tests | ✓ |
| III. Envoi sûr | mêmes vérifications avant mise en file ; inconnu → DLQ, jamais relancé ; « accepté par le téléphone » conservé par l'affichage de la passe | ✓ |
| IV. Tests sans effet réel | faux téléphone, bases temporaires | ✓ |
| V. CLI simple et stable | codes 0/1/2/3/4 conservés (4 désormais possible sans `--queue`) ; sortie et JSON de `send` alignés sur `--queue` (choix de l'utilisateur, Q2, v0.x) ; `--queue` accepté | ✓ (changement de format assumé) |
| VI. Envoi dès que possible | appliqué à tout `bsms send` : c'est l'objet de la feature | ✓ |
| Qualité | cycle Spec Kit, gofmt/vet/test, README et aide dans le même changement | ✓ |

Réévaluation après conception : aucun écart. Le changement de format de sortie est documenté
(README, notes de version).

## Project Structure

### Documentation (this feature)

```text
specs/022-send-history/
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
cli.go          # RunE de send : file par défaut (R1), options sans --queue (R2), 0 argument (R3) ; aide ; suppression de l'envoi direct et de sendGroup (R5)
output.go       # suppression de sendError/sendDetails/groupSendError si plus utilisés (R5)
cli_test.go     # tests d'envoi adaptés (R6) ; pipe sans destinataire ; 0 argument au terminal
queue_test.go, mask_test.go, contacts_cli_test.go, events_cli_test.go, serve_test.go, demo_test.go  # attentes de sortie adaptées
README.md       # section send, file d'attente, garde-fou démo
```

**Structure Decision**: pas de nouveau fichier ; `send` réutilise `enqueueAll` et `pollQueued`.

## Complexity Tracking

Aucune violation à justifier.
