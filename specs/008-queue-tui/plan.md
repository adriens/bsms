# Implementation Plan: Console interactive de la file (`bsms tui`)

**Branch**: `008-queue-tui` | **Date**: 2026-12-31 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `specs/008-queue-tui/spec.md`

## Summary

Nouvelle commande `bsms tui` : console plein écran, façon k9s, pour suivre et gérer la file
`default`. Trois vues (file, historique, DLQ) avec les colonnes de `queue list` / `history` /
`dlq`, un bandeau (base, état du traitement, compteurs, filtre), un détail par SMS, un filtre
`/`, des commandes `:`, une aide `?`. Actions : annuler, priorité, rejouer, effacer, toutes
confirmées, avec confirmation renforcée pour rejouer un résultat inconnu ; touche `p` pour une
passe.

La console lit et écrit directement la base partagée, comme la CLI (décision B de 007). Elle se
met à jour en surveillant `PRAGMA data_version` toutes les 500 ms sur la connexion du store
(R2). Les actions appellent les fonctions existantes du store, qui jugent sur l'état réel
(R4). Après un rejeu, sans `serve` qui envoie, elle lance une passe unique avec la `pass`
existante, en arrière-plan, sans rien écrire hors de l'écran (R6).

Une seule nouvelle dépendance : `charm.land/bubbletea/v2`, de l'écosystème charm déjà utilisé
(R1). Aucune migration.

## Technical Context

**Language/Version**: Go 1.27 (module `github.com/adriens/bsms`)

**Primary Dependencies**: existantes (cobra, fang, lipgloss v2, `modernc.org/sqlite`) ;
**nouvelle** : `charm.land/bubbletea/v2` v2.4.x (R1)

**Storage**: SQLite existant, sans changement de schéma ; lectures ajoutées : `queueView`,
`stateCounts`, `messageIDOf`, `dataVersion` ([data-model.md](./data-model.md))

**Testing**: `go test` ; modèle bubbletea piloté par `Update` (touches, taille, tics) et vérifié
par `View()` et la base temporaire ; `fakePhone`, `fakeClock`, dossiers de verrou temporaires ;
aucun terminal réel (R9)

**Target Platform**: Linux, terminal ≥ 80×24

**Project Type**: CLI mono-binaire (nouvelle commande interactive)

**Performance Goals**: changement visible < 2 s (SC-001, tic 500 ms) ; réaction à une touche
< 100 ms avec 10 000 SMS en historique (SC-004, fenêtre de 500 lignes, filtre SQL)

**Constraints**: `CGO_ENABLED=0` ; aucun port, aucun démarrage de `serve` (principe I) ; rien
sur stdout/stderr ni journal pendant l'exécution (FR-011) ; terminal restauré sur toute sortie
(FR-014) ; messages en français

**Scale/Scope**: ~800 lignes de Go (`tui.go`, `tui_view.go`) + tests, 4 lectures du store,
README

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principe | Vérification | État |
|----------|--------------|------|
| I. Local et Bluetooth | aucun port ; ne démarre pas `serve` ; lit seulement son état (`readServeState`) ; passes par BlueZ via la `pass` existante | ✅ |
| II. Données protégées | numéros et textes affichés seulement à l'écran de l'utilisateur qui a lancé la console (résultat demandé) ; aucun journal, `--verbose` refusé, rien sur stdout/stderr | ✅ |
| III. Envoi sûr (NN) | actions jugées par le store sur l'état réel (FR-010) ; confirmation rappelant numéro et nom ; rejeu d'un résultat inconnu : avertissement de doublon et saisie de « oui » (R5) ; aucune relance automatique : la passe ne reprend que les SMS en attente ; un seul envoyeur (verrou de transfert) ; résumé « accepté par le téléphone » repris de la passe | ✅ |
| IV. Tests sans effet réel (NN) | modèle testé sans terminal, `fakePhone`, base et verrous temporaires ; validation réelle manuelle avec accord | ✅ |
| V. CLI simple et stable | une commande `tui` ; codes 0/1/2 ; refus hors terminal en erreur d'usage ; dépendance bubbletea justifiée (R1) | ✅ |
| VI. Envoi dès que possible | rejeu suivi d'une passe immédiate sans `serve` qui envoie (Q1 → A), sinon `serve` s'en charge ; touche `p` | ✅ |
| Qualité | `gofmt`, `go vet`, `go test` ; pas de migration ; README et aide dans le même changement | ✅ |

Re-vérification post-design : ✅ inchangé ([data-model.md](./data-model.md),
[contracts/cli.md](./contracts/cli.md)).

## Project Structure

### Documentation (this feature)

```text
specs/008-queue-tui/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   └── cli.md           # commande, refus, vues, touches, confirmations, détail
├── checklists/requirements.md
└── tasks.md             # /speckit-tasks
```

### Source Code (repository root)

```text
tui.go            # commande tui (refus, annotation stepTimeout), programme bubbletea, modèle :
                  # Update (touches, tics, résultats d'actions et de passe), passe en arrière-plan
tui_view.go       # rendu : bandeau, tableaux (renderer existant), détail, aide, confirmations,
                  # message « agrandis le terminal »
tui_test.go       # modèle piloté par messages : vues, filtre, détail, actions, confirmations,
                  # refus sur état réel, passe après rejeu, serve détecté, quitter pendant une passe
store.go          # queueView, stateCounts, messageIDOf, dataVersion
store_test.go     # tests de ces lectures (filtre, limite, total)
cli.go            # newRootCmd : ajoute newTUICmd
live.go           # isTerminal accessible pour stdin (refus hors terminal)
README.md         # section « Console (bsms tui) » : vues, touches, captures texte
go.mod / go.sum   # charm.land/bubbletea/v2
```

**Structure Decision**: deux fichiers `tui*.go` isolent l'interface ; la file, les actions et la
passe restent dans le cœur existant, partagé avec la CLI et `serve`.

## Complexity Tracking

| Écart | Pourquoi | Alternative plus simple rejetée |
|-------|----------|---------------------------------|
| Dépendance `charm.land/bubbletea/v2` | mode brut, écran alternatif, touches, redimensionnement et restauration du terminal (FR-014, FR-015) | ANSI à la main : ~1 000 lignes de code de terminal à maintenir ; voir R1 |
