# Implementation Plan: Vider la file et effacer un SMS

**Branch**: `005-queue-purge` | **Date**: 2026-12-31 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `specs/005-queue-purge/spec.md`

## Summary

Deux nouvelles sous-commandes de `bsms queue` :

- `bsms queue purge [--all] [--force]` supprime définitivement les SMS en attente de la file
  `default` (avec `--all`, aussi l'historique et la DLQ), après une confirmation qui annonce les
  nombres par priorité (et par état avec `--all`).
- `bsms queue delete <id>... [--force]` supprime définitivement un ou plusieurs SMS par leur
  numéro ; confirmation seulement si l'un d'eux est en attente.

Un SMS en cours d'envoi (`sending`) n'est jamais touché. Les suppressions sont des `DELETE`
SQL conditionnés par l'état, donc atomiques face à `claimNext` (SQLite sérialise les
écritures). Le vidage ne retire que les SMS annoncés (instantané par numéro maximal). Les SMS
rejoués à partir d'un SMS effacé restent intacts (clés étrangères `ON DELETE SET NULL`). Aucune
nouvelle dépendance, aucune migration ; `secure_delete` efface le contenu supprimé du fichier.

## Technical Context

**Language/Version**: Go 1.27 (module `github.com/adriens/bsms`)

**Primary Dependencies**: existantes uniquement (cobra, fang, lipgloss v2, `modernc.org/sqlite`)

**Storage**: SQLite existant ; pas de changement de schéma ; ajout de `_pragma=secure_delete(1)`
au DSN et d'un `wal_checkpoint(TRUNCATE)` après effacement ([research.md](./research.md) R4)

**Testing**: `go test` ; bases temporaires (`t.TempDir()`), `interactive` et stdin simulés,
passe concurrente simulée par `claimNext` ; vérification qu'aucune sortie ne contient de
numéro, d'alias ni de texte (FR-011)

**Target Platform**: Linux (inchangé)

**Project Type**: CLI mono-binaire

**Performance Goals**: vider 100 SMS en moins d'une seconde (SC-001) : une requête `DELETE`

**Constraints**: `CGO_ENABLED=0` ; codes de sortie stables (0, 1, 2) ; messages en français ;
contacts, groupes, réglages jamais touchés (FR-009)

**Scale/Scope**: ~250 lignes de Go + tests, README

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principe | Vérification | État |
|----------|--------------|------|
| I. Local et Bluetooth uniquement | aucune communication : opérations sur la base locale | ✅ |
| II. Données protégées | sorties et JSON : `#n`, états, priorités, nombres ; jamais numéro, alias ni texte (FR-011) ; contenu effacé réellement retiré du fichier (`secure_delete`, R4) | ✅ |
| III. Envoi sûr (NN) | un SMS est soit retiré soit envoyé, jamais les deux (FR-012, R2) ; `sending` jamais touché | ✅ |
| IV. Tests sans effet réel (NN) | bases temporaires, aucun téléphone | ✅ |
| V. CLI simple et stable | 2 sous-commandes, `--force` comme l'envoi à un groupe ; résultats sur stdout, confirmation et avertissements sur stderr ; codes 0/1/2 ; aucune dépendance | ✅ |
| Contraintes techniques | pas de migration (pragma de connexion seulement) | ✅ |
| Qualité | `gofmt`, `go vet`, `go test` ; README dans le même changement | ✅ |

Re-vérification post-design : ✅ inchangé ([data-model.md](./data-model.md),
[contracts/cli.md](./contracts/cli.md)).

## Project Structure

### Documentation (this feature)

```text
specs/005-queue-purge/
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
store.go         # MODIFIÉ : DSN secure_delete ; purgeTargets (instantané : max id, nombres par
                 #   priorité/état, #n en cours) ; purgeQueue (DELETE … RETURNING conditionné) ;
                 #   deleteSMS (par numéro, refuse sending) ; checkpoint
queue_erase.go   # NOUVEAU : newQueuePurgeCmd, newQueueDeleteCmd, deleteError, annonces
queue_cli.go     # MODIFIÉ : enregistrement des 2 commandes, aide de `queue`
wizard.go        # MODIFIÉ : confirmErase (--force, terminal, réponse o/oui seulement)
output.go        # MODIFIÉ : JSON d'erreur de deleteError (effacés + échecs)
store_test.go    # MODIFIÉ : atomicité face à claimNext, instantané, rejeu, contacts intacts
queue_test.go    # MODIFIÉ : CLI (confirmation, refus, --force, --json, hors terminal, codes)
README.md        # MODIFIÉ : vider / effacer, différence avec cancel et la purge automatique
```

**Structure Decision**: package `main` plat (choix de 001–004) ; même patron que
`queue cancel` (store) et l'envoi à un groupe (confirmation).

## Complexity Tracking

Aucun écart à justifier.
