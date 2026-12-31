# Implementation Plan: Affichage animé du traitement de la file

**Branch**: `004-poll-live-display` | **Date**: 2026-12-31 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `specs/004-poll-live-display/spec.md`

## Summary

Dans un terminal, `bsms queue poll` (une passe ou `--watch`) affiche une ligne d'état animée sur
stderr (spinner, étape, `#n` et priorité, progression `n/N`, temps écoulé ou compte à rebours),
des lignes d'événements définitives au-dessus, puis un récapitulatif en tableau sur stdout.
Hors terminal, avec `--json`, `--plain` ou `TERM=dumb`, la sortie est identique à la v0.3.2.
La passe publie son état par un rappel (`status`) ; un afficheur maison (`live.go`) redessine la
ligne toutes les 100 ms dans sa propre goroutine. Aucune nouvelle dépendance : Lip Gloss
(styles, troncature, tableau) et `charmbracelet/x/term` (largeur) sont déjà là ; pas de Bubble Tea.

## Technical Context

**Language/Version**: Go 1.27 (module `github.com/adriens/bsms`)

**Primary Dependencies**: existantes uniquement (cobra, fang, lipgloss v2, `charmbracelet/x/term`, godbus, `modernc.org/sqlite`) ([research.md](./research.md) R1)

**Storage**: aucun changement de schéma ; l'état affiché est éphémère

**Testing**: `go test` ; afficheur testé avec un `bytes.Buffer`, une horloge et un mode « terminal » injectés ; passe testée avec le téléphone simulé et un `status` enregistreur ; vérification qu'aucune sortie ne contient de numéro, d'alias ni de texte (SC-006)

**Target Platform**: Linux, terminal ANSI (inchangé : BlueZ + `bluez-obexd`)

**Project Type**: CLI mono-binaire

**Performance Goals**: rafraîchissement 10 fois par seconde ; l'envoi n'attend jamais l'affichage (SC-004 : ≤ 2 %)

**Constraints**: `CGO_ENABLED=0` ; sortie hors terminal octet pour octet identique (SC-003) ; journaux sans contact (principe II) ; codes de sortie inchangés ; terminal toujours rétabli (SC-005)

**Scale/Scope**: ~400 lignes de Go + tests

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principe | Vérification | État |
|----------|--------------|------|
| I. Local et Bluetooth uniquement | affichage local seulement | ✅ |
| II. Données protégées | ligne animée, événements et récapitulatif : `#n`, priorité, état, cause, compteurs ; jamais numéro, alias, nom ni texte (FR-006, Q1) ; testé | ✅ |
| III. Envoi sûr (NN) | logique d'envoi inchangée ; l'afficheur ne fait qu'observer | ✅ |
| IV. Tests sans effet réel (NN) | téléphone simulé, bases temporaires, terminal simulé | ✅ |
| V. CLI simple et stable | nouvelle option `--plain` ; sortie hors terminal et JSON inchangée ; récapitulatif (résultat) sur stdout, animation et événements sur stderr ; codes inchangés ; aucune dépendance (R1) | ✅ |
| Contraintes techniques | pas de migration | ✅ |
| Qualité | `gofmt`, `go vet`, `go test` ; README dans le même changement | ✅ |

Re-vérification post-design : ✅ inchangé ([data-model.md](./data-model.md), [contracts/cli.md](./contracts/cli.md)).

## Project Structure

### Documentation (this feature)

```text
specs/004-poll-live-display/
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
live.go          # NOUVEAU : liveDisplay (goroutine de rendu, spinner, ligne d'état tronquée,
                 #   lignes définitives au-dessus, writer pour --verbose, Stop qui rétablit le
                 #   curseur), formats des événements et du compte à rebours
queue.go         # MODIFIÉ : pass.status (connexion, envoi #n n/N, terminé) ; watch publie
                 #   attente / nouvel essai à l'heure H ; cumul de session
queue_cli.go     # MODIFIÉ : --plain, choix journal brut / animé, récapitulatif tableau ou ligne
output.go        # MODIFIÉ (si besoin) : liveEnabled(stderr) (terminal, TERM≠dumb)
live_test.go     # NOUVEAU : rendu, troncature, NO_COLOR, Stop, absence de contact
queue_test.go    # MODIFIÉ : status de la passe et du watch ; sortie hors terminal inchangée
README.md        # MODIFIÉ : affichage animé, --plain
```

**Structure Decision**: package `main` plat (choix de 001–003). La passe ne connaît pas
l'afficheur : elle appelle `status` et `log` (rappels optionnels), comme `log` aujourd'hui.

## Complexity Tracking

Aucun écart à justifier.
