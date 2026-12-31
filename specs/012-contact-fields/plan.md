# Implementation Plan: Fiche contact enrichie (identifiant client, e-mail, opt-out…)

**Branch**: `012-contact-fields` | **Date**: 2027-01-01 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `specs/012-contact-fields/spec.md`

## Summary

La table `contact` gagne prénom, nom de famille, identifiant client (unique s'il est renseigné),
e-mail, organisation, fonction, anniversaire, langue et refus des SMS daté ; `name` est renommé
`display_name` (option et clé JSON `name` conservées). Une migration versionnée (4) renomme,
ajoute et contraint les colonnes en base (`CHECK`, index unique partiel), sans perte. Le nom
affiché est calculé (`display_name` → « Prénom Nom » → alias).

Le refus des SMS est appliqué à trois endroits partagés par le CLI et l'API : à la résolution des
destinataires (alias, numéro, groupe), à la mise en file (dérogation explicite
`--ignore-opt-out` / `ignoreOptOut`, mémorisée par `sms.ignore_opt_out`) et juste avant l'envoi
(annulation des SMS en file devenus interdits, exclusion dans `claimNext`). L'import vCard reprend
N, EMAIL, ORG, TITLE et BDAY. Aucune nouvelle dépendance.

## Technical Context

**Language/Version**: Go 1.27 (module `github.com/adriens/bsms`)

**Primary Dependencies**: existantes (cobra, fang, lipgloss v2, `modernc.org/sqlite` v1.64 /
SQLite 3.54) ; aucune nouvelle

**Storage**: SQLite existant ; migration 4 : `contact` (renommage + 10 colonnes + 2 index),
`sms.ignore_opt_out` ([data-model.md](./data-model.md))

**Testing**: `go test` sur bases temporaires ; test de migration depuis une base au schéma 3 ;
tests des contraintes en écriture SQL directe ; `fakePhone` pour l'annulation avant envoi ;
`httptest` pour l'API ; aucun Bluetooth

**Target Platform**: Linux (BlueZ, obexd)

**Project Type**: CLI mono-binaire avec un mode démon (`serve`)

**Performance Goals**: contrôle du refus par numéro en O(log n) via l'index partiel ; aucun
impact mesurable sur l'envoi

**Constraints**: `CGO_ENABLED=0` ; aucun champ de contact dans les journaux (principe II) ;
codes de sortie stables ; messages en français ; compatibilité ascendante du CLI et du JSON

**Scale/Scope**: ~500 lignes de Go + tests ; README, `openapi.json`

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principe | Vérification | État |
|----------|--------------|------|
| I. Local et Bluetooth | aucun port ni service ajouté ; validation de l'e-mail sans DNS | ✅ |
| II. Données protégées | nouveaux champs dans la base locale existante (0600) ; jamais journalisés (R10) ; exemples et tests fictifs (`example.nc`, `CRM-0001`, +6870000xx) ; affichage seulement sur demande (`show`, `list`) | ✅ |
| III. Envoi sûr (NN) | le refus bloque alias, numéro et membres de groupe, sur tous les canaux ; dérogation explicite et tracée ; SMS déjà en file annulés avant envoi, sans fenêtre de course (R5) ; nom affiché et numéro toujours montrés | ✅ |
| IV. Tests sans effet réel (NN) | bases temporaires, `fakePhone`, `httptest` | ✅ |
| V. CLI simple et stable | options ajoutées, `--name` et clé `name` conservés ; refus → code 1, valeur invalide → code 2 ; aucune dépendance | ✅ |
| VI. Envoi dès que possible | inchangé ; l'annulation pour refus est une règle de sûreté (principe III prime) | ✅ |
| Qualité | migration versionnée sans perte, vérifiée par test ; README dans le même changement | ✅ |

Re-vérification post-design : ✅ inchangé ([data-model.md](./data-model.md),
[contracts/cli.md](./contracts/cli.md), [contracts/http.md](./contracts/http.md)).

## Project Structure

### Documentation (this feature)

```text
specs/012-contact-fields/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── cli.md
│   └── http.md
└── tasks.md             # /speckit-tasks
```

### Source Code (repository root)

```text
store.go           # migration 4 ; smsColumns + ignore_opt_out ; claimNext exclut les refus ;
                   # cancelOptedOut ; enqueueAll/enqueueMessage reçoivent la dérogation
contacts.go        # contact (nouveaux champs, label()), contactColumns/scanContact,
                   # validateurs (email, birthday, language, clientID), contactInput,
                   # add/update, findByClientID, listContacts (recherche élargie),
                   # resolve (exclus), optOutError, numberOptedOut
contacts_cli.go    # options add/edit, show --client-id, colonne « refus », --name synonyme
wizard.go          # nouvelles questions (R11)
vcard.go           # N/EMAIL/ORG/TITLE/BDAY ; import et --replace (R9)
cli.go             # send : contrôle par numéro (base existante seulement), --ignore-opt-out,
                   # exclus dans confirmation, récapitulatif, --dry-run et JSON
queue.go           # balayage cancelOptedOut avant chaque réservation, journalisé sans PII
api.go             # ignoreOptOut, 400 pour refus, exclus des groupes
openapi.json       # ignoreOptOut, cas 400
README.md          # champs, refus des SMS, --client-id, import
*_test.go          # store_test (migration, CHECK, claim), contacts_test, contacts_cli_test,
                   # vcard_test, cli_test, queue_test, api_test
```

**Structure Decision**: projet Go à plat existant (package `main` à la racine) ; pas de nouveau
fichier source, chaque changement va dans le fichier qui porte déjà la responsabilité.

## Complexity Tracking

Aucun écart à justifier.
