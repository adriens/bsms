# Implementation Plan: Envoi immédiat après mise en file

**Branch**: `006-send-autopoll` | **Date**: 2026-12-31 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `specs/006-send-autopoll/spec.md`

## Summary

`bsms send --queue` enchaîne, après la mise en file, une passe identique à `bsms queue poll`
(toute la file, par priorité). La mise en file est validée en base avant toute tentative
Bluetooth : un échec de la passe ne perd rien. Le code de sortie est celui du bilan de la
passe (0/1/3/4). `--no-poll` rétablit le comportement de la v0.5.0 à l'octet près.

Le code de la passe est mutualisé : `queue poll` et `send --queue` appellent une même méthode
`(a *app) runPass`, qui choisit l'affichage animé ou brut. Seule différence : l'attente du
verrou de transfert est bornée par `--timeout` pour `send` (le service peut tenir le verrou
longtemps) ; verrou non obtenu → les SMS restent en attente, code 4. Aucune dépendance, aucune
migration.

## Technical Context

**Language/Version**: Go 1.27 (module `github.com/adriens/bsms`)

**Primary Dependencies**: existantes uniquement (cobra, fang, lipgloss v2, `modernc.org/sqlite`)

**Storage**: SQLite existant, inchangé

**Testing**: `go test` ; bases temporaires, `fakePhone` (joignable, injoignable, rejet,
inconnu), verrou de transfert tenu par le test (R3), sortie `--no-poll` comparée à la v0.5.0

**Target Platform**: Linux (inchangé)

**Project Type**: CLI mono-binaire

**Performance Goals**: verrou occupé → la commande rend la main en `--timeout` + 1 s (SC-004)

**Constraints**: `CGO_ENABLED=0` ; codes de sortie stables (0, 1, 2, 3, 4) ; messages en
français ; aucune ligne de traitement avec numéro, alias ou texte

**Scale/Scope**: ~120 lignes de Go + tests, README

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principe | Vérification | État |
|----------|--------------|------|
| I. Local et Bluetooth uniquement | même passe MAP que `queue poll` | ✅ |
| II. Données protégées | lignes de passe : `#n`, états, nombres (journal existant) ; la ligne de mise en file garde le destinataire comme aujourd'hui | ✅ |
| III. Envoi sûr (NN) | mise en file commitée avant la passe (R1) ; verrou de transfert + `claimNext` : jamais deux envois (R3) ; résultat inconnu jamais réessayé (passe inchangée) | ✅ |
| IV. Tests sans effet réel (NN) | `fakePhone`, bases et dossiers de verrou temporaires | ✅ |
| V. CLI simple et stable | une option `--no-poll` ; changement de comportement par défaut assumé et documenté (README, notes de version) ; stdout résultats, stderr affichage ; aucune dépendance | ✅ |
| Qualité | `gofmt`, `go vet`, `go test` ; README dans le même changement | ✅ |

Re-vérification post-design : ✅ inchangé ([data-model.md](./data-model.md),
[contracts/cli.md](./contracts/cli.md)).

## Project Structure

### Documentation (this feature)

```text
specs/006-send-autopoll/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/cli.md
├── checklists/requirements.md
└── tasks.md             # /speckit-tasks
```

### Source Code (repository root)

```text
cli.go          # send : --no-poll, validation, branche queued → runPass ; rappel urgent
queue_cli.go    # runPass (extrait de newQueuePollCmd/pollLive), utilisé par poll et send
queue.go        # pass.lockWait ; verrou non obtenu → passSummary.busy, err() → errPending
output.go       # JSON d'erreur de queuedPollError (mise en file + bilan)
queue_test.go   # tests send --queue (passe, injoignable, verrou, JSON, --no-poll)
README.md       # « File d'attente » : nouveau défaut, --no-poll
```

**Structure Decision**: fichiers existants uniquement ; pas de nouveau fichier Go.

## Complexity Tracking

Aucune violation de la constitution.
