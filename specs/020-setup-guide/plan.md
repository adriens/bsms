# Implementation Plan: Setup guidé jusqu'au bout

**Branch**: `020-setup-guide` | **Date**: 2027-01-01 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `specs/020-setup-guide/spec.md`

## Summary

`bsms setup` guide l'utilisateur jusqu'au bout : il propose puis enregistre le numéro du
téléphone (`phone.number`), offre un SMS de test envoyé au téléphone lui-même et vérifie sa
réception, et anime chaque étape d'attente avec l'indicateur déjà utilisé par `queue poll`.
Tout reste dans `setup.go` et `live.go` ; aucune dépendance, aucune migration.

## Technical Context

**Language/Version**: Go 1.27 (module `github.com/adriens/bsms`), `CGO_ENABLED=0`

**Primary Dependencies**: existantes uniquement : cobra, lipgloss v2, `charmbracelet/x/ansi`
(indicateur `liveDisplay`), `nyaruka/phonenumbers` (via `normalizeContactNumber`), godbus.

**Storage**: base SQLite existante ; seul le réglage `phone.number` est écrit (table `setting`).
Aucune migration.

**Testing**: `go test` ; `btSetup` et `phone` simulés (`fakeSetup`, `simPhone` / faux `session`),
`isTTY` remplacé pour l'animation ; aucun SMS réel, aucun téléphone contacté.

**Target Platform**: Linux (amd64, arm64, armv7), BlueZ 5 ; tout bureau ou aucun.

**Project Type**: CLI Go, un seul paquet `main` à la racine.

**Performance Goals**: résultat du SMS de test en ≤ 90 s (SC-003) ; animation à 100 ms comme
`queue poll`.

**Constraints**:
- aucun envoi sans réponse positive, ni avec `--json`, hors terminal, setup incomplet ou numéro
  non réglé (FR-011, constitution III/IV) ;
- la vérification de réception ne modifie ni la base ni le téléphone (FR-013, R3) ;
- pas d'animation hors terminal, avec `--json`, `TERM=dumb`, ni pendant une question (FR-016) ;
- le verrou de transfert est libéré entre deux consultations (serve garde la main, R4).

**Scale/Scope**: `setup.go` (askNumber, testSMS, étapes animées, rapport scindé),
`live.go` (phase générique `phaseStep`), `setup_test.go`, `live_test.go`, README, aide de setup.

## Constitution Check

| Principe | Vérification | État |
|---|---|---|
| I. Local et Bluetooth uniquement | envoi et lecture par MAP existants ; aucun réseau | ✓ |
| II. Données personnelles | numéro affiché seulement dans le terminal de l'utilisateur (masqué avec `--mask`) ; jamais dans le journal ni le JSON ; données fictives dans les tests | ✓ |
| III. Envoi sûr | numéro affiché dans la question ; numéro validé ; succès présenté comme « accepté par le téléphone » ; résultat inconnu jamais relancé | ✓ |
| IV. Tests sans effet réel | faux téléphone ; l'envoi réel demande une réponse à une question qui affiche le numéro (acceptation explicite, choix de l'utilisateur #68) | ✓ |
| V. CLI simple et stable | sortie JSON et codes de sortie inchangés ; hors terminal, sortie texte identique ; messages français avec consigne | ✓ |
| VI. Envoi dès que possible | le test passe par le verrou de transfert ; serve n'est bloqué que le temps d'une consultation | ✓ |
| Qualité | cycle Spec Kit, gofmt/vet/test, README et aide dans le même changement | ✓ |

Réévaluation après conception : aucun écart.

## Project Structure

### Documentation (this feature)

```text
specs/020-setup-guide/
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
setup.go        # askNumber (R1), testSMS + findTestSMS (R2-R4), r.busy (R5), writeSetup scindé (R6)
live.go         # phaseStep + Label dans liveStatus (R5)
setup_test.go   # numéro proposé/tapé/passé, SMS de test (accepté, refusé, inconnu, non reçu), sans animation hors terminal
live_test.go    # rendu de phaseStep
README.md       # section setup : numéro, SMS de test, animations
```

**Structure Decision**: paquet `main` unique ; la logique (choix du numéro, reconnaissance du
SMS de test, garde de l'animation) est testée avec les faux `btSetup` et `session` existants.

## Complexity Tracking

Aucun écart.
