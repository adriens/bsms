# Implementation Plan: Carnet d'adresses et envoi par alias

**Branch**: `003-address-book` | **Date**: 2026-12-31 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `specs/003-address-book/spec.md`

## Summary

Ajouter à `bsms` un carnet de contacts et de groupes dans la base SQLite de la 002 (migration 2) :
`send` accepte un alias ou un nom de groupe à la place d'un numéro (numéro et nom toujours
affichés, numéro figé à la mise en file), les commandes `contact`, `group` et `config` gèrent le
carnet, l'import vCard et l'indicatif par défaut. L'unicité de l'alias est garantie par la base
(`id` clé primaire + `key UNIQUE` insensible à la casse, triggers pour l'espace de noms partagé
avec les groupes). Complétion shell des alias et assistant interactif en bibliothèque standard :
aucune nouvelle dépendance.

## Technical Context

**Language/Version**: Go 1.27 (module `github.com/adriens/bsms`, `go 1.27.5`)

**Primary Dependencies**: existantes uniquement (cobra, fang, lipgloss, godbus, `modernc.org/sqlite`) ; vCard, prompts et suggestions en stdlib ([research.md](./research.md) R4, R6, R9)

**Storage**: `bsms.db` de la 002 ; migration 2 : `contact`, `contact_group`, `group_member`, `setting`, colonnes `sms.alias` et `sms.group_name` ([data-model.md](./data-model.md))

**Testing**: `go test` ; base `t.TempDir()`, téléphone simulé, entrée de l'assistant et détection de terminal injectées ; fichiers `testdata/*.vcf` fictifs (2.1 QP, 3.0, 4.0)

**Target Platform**: Linux avec BlueZ et `bluez-obexd` (inchangé)

**Project Type**: CLI mono-binaire

**Performance Goals**: recherche et complétion < 0,5 s sur 1 000 contacts (SC-004, SC-009)

**Constraints**: `CGO_ENABLED=0` ; `send <numéro>` sans base (comportement 001) ; journaux sans alias, nom ni numéro ; codes 0–4 inchangés ; aucun envoi vers un destinataire ambigu ou inconnu

**Scale/Scope**: usage personnel ; ~1 000 contacts au plus ; +~1 300 lignes de Go

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principe | Vérification | État |
|----------|--------------|------|
| I. Local et Bluetooth uniquement | carnet dans la base locale ; import d'un fichier local, pas de PBAP ni de réseau | ✅ |
| II. Données protégées | contacts dans `bsms.db` (`0700`/`0600` de la 002) ; journaux `--watch` et étapes `--verbose` sans alias, nom ni numéro (R10, y compris l'étape existante de `send`) ; alias, nom et numéro seulement dans les résultats demandés et les messages d'erreur interactifs (suggestions), permis par la v1.0.1 ; tests et exemples fictifs (`+687000xxx`) | ✅ |
| III. Envoi sûr (NN) | alias inconnu → refus code 2 sans envoi, suggestions seulement dans l'erreur, jamais de correspondance floue ; numéro et nom affichés avant/au résultat ; groupe : confirmation ou `--force`, arrêt au premier résultat inconnu, aucune relance | ✅ |
| IV. Tests sans effet réel (NN) | téléphone simulé, bases temporaires, `BSMS_DB` dans le quickstart | ✅ |
| V. CLI simple et stable | `send <numéro>` inchangé ; nouvelles commandes `contact`, `group`, `config` et option `--force` ; codes inchangés ; stdout/stderr respectés ; aucune dépendance | ✅ |
| Contraintes techniques | migration versionnée 2, migration 1 intacte | ✅ |
| Qualité | `gofmt`, `go vet`, `go test` ; README dans le même changement | ✅ |

Remarque : la constitution parle d'un téléphone Android et d'« accès aux contacts » du
téléphone ; le carnet est local à bsms et n'accède pas aux contacts du téléphone (import d'un
fichier exporté par l'utilisateur) : pas d'écart.

Re-vérification post-design : ✅ inchangé ([data-model.md](./data-model.md), [contracts/](./contracts/)).

## Project Structure

### Documentation (this feature)

```text
specs/003-address-book/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── cli.md
│   └── json-output.md
├── checklists/requirements.md
└── tasks.md             # /speckit-tasks
```

### Source Code (repository root)

```text
contacts.go        # NOUVEAU : règles d'alias et de numéro (indicatif), requêtes contact/groupe/
                   #   setting, résolution d'un destinataire, suggestions (préfixe, Levenshtein)
vcard.go           # NOUVEAU : parseur vCard 2.1/3.0/4.0 (repli, QP, TYPE, tel:), dérivation d'alias,
                   #   calcul du plan d'import
wizard.go          # NOUVEAU : prompter (stdin/stderr, contexte), assistants contact et groupe,
                   #   confirmation o/N d'un envoi à un groupe
contacts_cli.go    # NOUVEAU : commandes contact|group|config, rendus, complétion
store.go           # MODIFIÉ : migration 2, enqueue/scanSMS/replay avec alias et group_name
cli.go             # MODIFIÉ : send → résolution, --force, envoi de groupe (session unique), aide
queue_cli.go       # MODIFIÉ : affichage « alias (numéro) » dans list/history/dlq
output.go          # MODIFIÉ (si besoin) : erreurs avec suggestions en JSON
contacts_test.go, vcard_test.go, wizard_test.go, contacts_cli_test.go   # NOUVEAUX
cli_test.go, store_test.go   # MODIFIÉS : send par alias/groupe, migration 1→2
testdata/*.vcf     # NOUVEAUX : fiches fictives
README.md          # MODIFIÉ : carnet, groupes, import, indicatif, complétion
```

**Structure Decision**: package `main` plat (choix de 001/002). La base n'est ouverte par `send`
que si le destinataire est un nom ; les nouvelles commandes passent par `withStore`.

## Complexity Tracking

Aucun écart à justifier.
