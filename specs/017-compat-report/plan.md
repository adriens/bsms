# Implementation Plan: `bsms compat`, un retour de compatibilité pré-rempli

**Branch**: `017-compat-report` | **Date**: 2027-01-01 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `specs/017-compat-report/spec.md`

## Summary

`bsms compat` vérifie le téléphone sans rien envoyer, rassemble ce qui est déjà connu et
affiche un rapport suivi d'un lien vers une issue pré-remplie.

Trois vérifications sans effet (R4) :
- `devices` ;
- `check` (session MAP et dossiers) ;
- lecture de la boîte de réception (nombre d'entrées seulement, jamais `Message`).

Les informations relevées viennent du cache de BlueZ, lu par un seul `GetManagedObjects` (R1) :
- la marque, déduite de l'identifiant constructeur du `Modalias` selon une table bornée (R2) ;
- le type d'appareil, par la classe, et les profils nommés, par les UUID (R3) ;
- la batterie ;
- les versions, la distribution et le bureau, déjà lus pour `about`.

Au plus trois questions (marque si inconnue, modèle, Android) en terminal (R6). Le lien est
construit avec `net/url`, borné à 8 000 caractères (R7), et n'est jamais ouvert. Le gabarit
d'issue reçoit le champ `rapport`. Refus en mode démo (R8). Aucune dépendance nouvelle.

## Technical Context

**Language/Version**: Go 1.27 (module `github.com/adriens/bsms`), `CGO_ENABLED=0`

**Primary Dependencies**: existantes uniquement :
- godbus/dbus v5 ;
- cobra, fang ;
- lipgloss v2 ;
- bibliothèque standard (`net/url`).

**Storage**: aucune écriture. La base n'est ouverte, si elle existe, que pour détecter une
base de démo (`isDemoDB`, en lecture seule).

**Testing**: `go test`. Les tests reposent sur :
- `fakePhone`, étendu : `bluetoothInfo` avec Modalias, Class et UUIDs ; erreurs d'ouverture ;
  `Inbox` compté ; `Send` et `Message` interdits ;
- `interactive` et stdin remplacés pour les questions ;
- `probes`, pour la distribution et BlueZ.

**Target Platform**: Linux (amd64, arm64, armv7), BlueZ 5.

**Project Type**: CLI Go, un seul paquet `main` à la racine.

**Performance Goals**: hors questions, moins de 5 s pour un téléphone joignable ; c'est
l'ouverture MAP qui domine. SC-001 : moins de 2 minutes au total.

**Constraints**:
- aucun SMS envoyé ni marqué lu ; aucun réseau ; aucun navigateur ;
- aucune donnée personnelle dans la sortie (FR-006) ;
- code 0 même en cas d'échec des vérifications.

**Scale/Scope**: une nouvelle commande :
- `compat.go` et `compat_vendor.go` ;
- trois champs de plus dans `btDevice` (obex.go) ;
- gabarit d'issue, README, COMPATIBILITE.md ;
- tests.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principe | Vérification | Statut |
|---|---|---|
| I. Local et Bluetooth uniquement | Aucun port, aucune connexion réseau, aucun navigateur lancé : le lien est seulement affiché (FR-008). | ✅ |
| II. Données personnelles protégées | Pas d'adresse, de numéro, de texte, de nom d'utilisateur ni de machine. Les adresses sont retirées des erreurs (R4). Le nom Bluetooth n'est publié que validé comme modèle (R6). Tests sur données fictives. | ✅ |
| III. Envoi sûr | Aucun envoi, même de test (FR-014) ; `Send` interdit par les tests. | ✅ |
| IV. Tests sans effet réel | `fakePhone` uniquement ; le test réel est manuel et en lecture seule. | ✅ |
| V. CLI simple et stable | Résultats sur la sortie standard, questions sur la sortie d'erreur. Messages en français avec conseils. Codes 0, 1 et 2. README mis à jour. Aucune dépendance. | ✅ |
| VI. Envoi dès que possible | Sans objet : aucune file touchée. | ✅ (sans objet) |

Réévaluation après la phase 1 : le design (R1–R8, contrat, modèle) respecte tous les principes.

## Project Structure

### Documentation (this feature)

```text
specs/017-compat-report/
├── plan.md
├── research.md          # R1–R8
├── data-model.md        # compatReport, compatCheck, compatFacts, compatAnswers
├── quickstart.md
├── contracts/
│   └── cli.md           # usage, questions, sortie texte et JSON, codes, gabarit
├── checklists/
│   └── requirements.md
└── tasks.md             # /speckit-tasks
```

### Source Code (repository root)

```text
compat.go          # nouveau : newCompatCmd, vérifications (R4), choix du téléphone (R5),
                   # questions (R6), rendu texte/JSON, lien (R7), refus démo (R8)
compat_vendor.go   # nouveau : table des constructeurs (R2), classe et profils (R3),
                   # nettoyage des adresses
compat_test.go     # nouveau : scénarios de quickstart.md
obex.go            # mapDevices lit Modalias, Class, UUIDs dans btDevice
about_snapshot.go  # btDevice : trois champs en plus (sans effet sur about)
cli.go             # enregistrement de newCompatCmd
cli_test.go        # fakePhone : bluetoothInfo et compteurs Send/Message
.github/ISSUE_TEMPLATE/compatibilite.yml  # champ rapport
README.md, COMPATIBILITE.md               # FR-013
```

**Structure Decision**: on garde le paquet unique à la racine, comme les features 001 à 016. Les
tables statiques (constructeurs, profils) vont dans `compat_vendor.go` pour que `compat.go`
garde le flux de la commande.

## Complexity Tracking

Aucune violation à justifier.
