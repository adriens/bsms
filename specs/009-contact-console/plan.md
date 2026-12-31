# Implementation Plan: Carnet et groupes dans la console

**Branch**: `009-contact-console` | **Date**: 2027-01-01 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `specs/009-contact-console/spec.md`

## Summary

`bsms console` gagne deux onglets, **4 contacts** et **5 groupes**, à côté de file, historique et
DLQ. L'onglet contacts liste le carnet (même ordre et même filtre que `bsms contact list`), ouvre
la fiche complète, et permet d'ajouter, modifier, marquer ou lever le refus des SMS et supprimer
un contact. L'édition passe par un formulaire plein écran qui couvre tous les champs de 012,
valide chaque champ à la saisie avec les validateurs existants et n'écrit que les champs changés.
L'onglet groupes permet de créer, renommer et supprimer un groupe, et d'en cocher les membres.
`bsms contact console` (alias `tui`) ouvre la même console sur l'onglet contacts.

Aucune migration, aucune nouvelle dépendance : la saisie de texte est faite à la main, comme le
filtre actuel ; les écritures réutilisent `addContact`, `updateContact`, `removeContact`,
`createGroup`, `renameGroup`, `removeGroup` et `changeMembers`.

## Technical Context

**Language/Version**: Go 1.27 (module `github.com/adriens/bsms`)

**Primary Dependencies**: existantes (cobra, fang, bubbletea v2, lipgloss v2, x/ansi,
`modernc.org/sqlite`) ; aucune nouvelle (pas de `bubbles`, R3)

**Storage**: SQLite existant, schéma inchangé (champs de la migration 4, 012)

**Testing**: `go test` sur bases temporaires ; le modèle de la console est piloté par messages
clavier sans terminal (`newTestTUI`, 008) ; aucun Bluetooth, aucune passe dans les tests des
nouveaux onglets

**Target Platform**: Linux, terminal ≥ 80×24

**Project Type**: CLI mono-binaire avec console plein écran

**Performance Goals**: liste et filtre < 0,5 s sur 1 000 contacts (SC-005) : une requête
`listContacts` + `groupsOf` par rechargement, cellules rendues une fois par chargement (comme 008)

**Constraints**: `CGO_ENABLED=0` ; aucun champ de contact dans un journal (principe II) ; codes
de sortie stables ; messages en français ; mêmes règles que le CLI pour chaque saisie (SC-003)

**Scale/Scope**: ~900 lignes de Go + tests ; README, aide de `bsms console`

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principe | Vérification | État |
|----------|--------------|------|
| I. Local et Bluetooth | aucun port, aucun service ; les onglets contacts et groupes ne contactent pas le téléphone | ✅ |
| II. Données protégées | affichage à la demande seulement ; aucune écriture sur stdout/stderr ni journal pendant la console ; `--verbose` refusé ; tests et exemples fictifs (+68700000x, `example.nc`, `CRM-0001`) | ✅ |
| III. Envoi sûr (NN) | aucun envoi ni mise en file depuis ces onglets ; le refus des SMS posé ici a le même effet que `contact edit --sms-opt-out` (annulation avant envoi déjà assurée par 012) | ✅ |
| IV. Tests sans effet réel (NN) | modèle piloté sans terminal, bases temporaires, aucune passe | ✅ |
| V. CLI simple et stable | `bsms console` inchangé pour les onglets 1–3 ; `bsms contact console` ajouté ; refus hors terminal en code 2 ; aucune dépendance | ✅ |
| VI. Envoi dès que possible | sans objet (aucun envoi) ; les passes de la console restent disponibles | ✅ |
| Qualité | README et aide mis à jour dans le même changement ; pas de migration | ✅ |

Re-vérification post-design : ✅ inchangé ([data-model.md](./data-model.md),
[contracts/cli.md](./contracts/cli.md)).

## Project Structure

### Documentation (this feature)

```text
specs/009-contact-console/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   └── cli.md
└── tasks.md             # /speckit-tasks
```

### Source Code (repository root)

```text
tui.go              # onglets 4/5 et :contacts/:groups ; aiguillage des touches par onglet ;
                    # tuiView.contacts/groups ; reload par type ; runTUI(…, start) ;
                    # Long/aide de bsms console ; écriture → rechargement explicite (R6)
tui_view.go         # onglets 1–5 ; compteurs du carnet ; cellules contacts et groupes ;
                    # fiche contact ; aide par onglet
tui_contacts.go     # NOUVEAU : actions des onglets contacts et groupes (ajout, édition,
                    # refus, suppression, groupes, membres), confirmations
tui_form.go         # NOUVEAU : formulaire contact (champs, saisie, validation à la frappe,
                    # aperçu numéro et nom affiché, champs changés) et son rendu
contacts_cli.go     # bsms contact console (alias tui)
store.go / contacts.go  # inchangés sauf besoin ponctuel (ex. compte des contacts, R7)
README.md           # onglets contacts et groupes, touches, bsms contact console
tui_test.go, tui_contacts_test.go (nouveau), contacts_cli_test.go
```

**Structure Decision**: projet Go à plat (package `main`). Deux nouveaux fichiers pour garder
`tui.go` lisible : la logique des onglets du carnet et le formulaire. Le reste suit les fichiers
qui portent déjà la responsabilité.

## Complexity Tracking

Aucun écart à justifier.
