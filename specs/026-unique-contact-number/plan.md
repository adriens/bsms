# Implementation Plan: Un numéro, un seul contact (alias, numéro et e-mail uniques)

**Branch**: `026-unique-contact-number` | **Date**: 2027-01-01 | **Spec**: [spec.md](./spec.md)

## Summary

Le carnet impose dans son schéma l'unicité de l'alias (déjà le cas), du numéro et de l'e-mail renseigné (insensible à la casse). La migration 8 fusionne d'abord les doublons existants dans le contact le plus ancien, dans la même transaction. Elle garde une copie de la base d'avant et un compte rendu privé, puis pose les index uniques. `contact add`/`edit`, la console et l'import vCard refusent un numéro ou un e-mail pris (code 2, propriétaire nommé). La notion d'expéditeur ambigu disparaît de la réception et du STOP.

## Technical Context

**Language/Version**: Go (version de `go.mod`), `CGO_ENABLED=0`, paquet `main` unique

**Primary Dependencies**: existantes uniquement (modernc.org/sqlite, cobra, Bubble Tea v2). Aucune nouvelle.

**Storage**: SQLite local `~/.config/bsms/bsms.db`, migration 8

**Testing**: `go test ./...` sur bases temporaires ; tests de migration depuis un schéma 7 (store_test.go)

**Target Platform**: Linux

**Project Type**: CLI + API locale

**Performance Goals**: migration d'un carnet de quelques milliers de contacts en moins d'une seconde

**Constraints**: tout ou rien (une transaction) ; copie de la base avant toute fusion ; aucun contact dans les journaux

**Scale/Scope**: ~10 fichiers Go touchés, 1 migration, 1 événement

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principe | Statut | Note |
|---|---|---|
| I. Local, sans réseau | ✅ | Rien de réseau. |
| II. Données personnelles | ✅ | Copie et compte rendu en 0600 à côté de la base. Détail affiché seulement sur un terminal ; `serve` et le journal n'ont que des nombres (R5). |
| III. Envoi sûr | ✅ | Renforcé : un numéro désigne au plus un contact. |
| IV. Tests sans effet réel | ✅ | Bases temporaires, données fictives. |
| V. CLI stable | ✅ | Refus en code 2 ; `from.ambiguous` gardé (toujours `[]`) pour la compatibilité JSON/API ; aucune dépendance. |
| VI. Envoi dès que possible | ✅ | La file n'est pas touchée. |
| Migration versionnée sans perte | ⚠️ justifié | La fusion supprime des contacts et abandonne des valeurs en conflit. Rien n'est perdu pour autant : copie intégrale de la base avant, compte rendu de chaque valeur abandonnée (voir Complexity Tracking). |

Re-check après la phase 1 : inchangé.

## Project Structure

### Documentation (this feature)

```text
specs/026-unique-contact-number/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/cli.md
└── tasks.md            # /speckit-tasks
```

### Source Code (repository root)

```text
store.go          # migration 8, étape Go par migration, copie avant fusion, st.upgrade
merge.go          # nouveau : mergeDuplicates, upgradeReport, fichier de compte rendu
contacts.go       # checkNumberFree, checkEmailFree, takenError, traduction UNIQUE
vcard.go          # emailOwner dans planImport
inbox.go          # resolveSender sans ambiguïté, applyStop simplifié
inbox_cli.go      # from.ambiguous toujours []
tui_inbox.go      # plus d'affichage ambigu
tui_form.go       # refus affiché dans le formulaire (via addContact/updateContact)
cli.go            # message de mise à jour une fois (withStore, withExistingStore)
output.go         # rendu JSON de takenError
journal.go        # événement contacts_merged
openapi.json      # ambiguous obsolète
README.md         # règle d'unicité, fusion à la mise à jour
specs/003-address-book/spec.md  # note : règle remplacée par 026
*_test.go         # merge_test.go, contacts_test.go, vcard_test.go, inbox_test.go, store_test.go
```

**Structure Decision**: paquet `main` unique existant ; la logique de fusion va dans un nouveau fichier `merge.go` pour rester lisible et testable seule.

## Complexity Tracking

| Écart | Pourquoi nécessaire | Alternative plus simple rejetée parce que |
|---|---|---|
| Migration qui supprime des contacts (règle « sans perte de données ») | L'index unique ne peut pas être posé tant que des doublons existent, sinon bsms n'ouvre plus la base | Tolérer les doublons anciens (déclencheurs) : écarté en clarification, l'ambiguïté resterait partout. Mitigation : copie intégrale avant fusion et compte rendu de chaque valeur abandonnée, donc aucune donnée irrécupérable. |
