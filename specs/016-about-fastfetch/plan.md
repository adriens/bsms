# Implementation Plan: `bsms about` façon fastfetch (l'état de bsms d'un coup d'œil)

**Branch**: `016-about-fastfetch` | **Date**: 2027-01-01 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `specs/016-about-fastfetch/spec.md`

## Summary

`bsms about` remplace sa carte centrée par une présentation façon fastfetch : un grand
symbole Bluetooth bleu, avec « bsms » en dégradé, à gauche, et une colonne de lignes
`clé  valeur` à droite. Les lignes couvrent bsms, système, Bluetooth, obex, d-bus, godbus, téléphone, base, file,
reçus, service, journal et liens, suivies d'une palette.

Un instantané est collecté en parallèle, sous un délai global de 800 ms (R1) :
- la base est lue en lecture seule, sans création, migration ni nettoyage (R2) ;
- BlueZ est interrogé par un seul `GetManagedObjects` (adaptateur, téléphone, batterie en
  cache), sans contacter le téléphone (R3) ;
- la version vient de `bluetoothd --version` (R4) ;
- obexd, les bus D-Bus (démon et version) et la version de godbus forment un bloc de lignes
  `obex`, `d-bus`, `godbus` sous `bluetooth`, via une sonde des bus indépendante (R4b) ;
- le système vient de la bibliothèque standard (R5) ;
- l'état du service se déduit du verrou de `serve` et du journal 015, sans joindre son port (R6).

L'animation existante joue pendant la collecte : au moins 300 ms, au plus 1 s (R9). `--json`
garde les champs actuels et ajoute une partie par domaine, avec `available`/`reason` (R10).
`--mask` masque l'en-tête et le téléphone à l'affichage (R11). Aucune dépendance nouvelle.

## Technical Context

**Language/Version**: Go 1.27 (module `github.com/adriens/bsms`), `CGO_ENABLED=0`

**Primary Dependencies**: existantes uniquement, sans nouvelle dépendance :
- godbus/dbus v5 (BlueZ) ;
- cobra, fang ;
- lipgloss v2 (mise en page), bubbletea v2 (animation) ;
- charmbracelet/x/term (largeur) ;
- modernc SQLite.

**Storage**: base SQLite existante, lue en lecture seule (`mode=ro`, `immutable=1` sans WAL,
comme `isDemoDB`). Aucune table ni migration (R2, [data-model.md](./data-model.md)).

**Testing**: `go test`, avec :
- bases temporaires créées par les tests (y compris de vieux schémas, en tronquant
  `migrations`) ;
- `fakePhone` étendu avec `bluetoothInfo` ;
- chemins os-release et `bluetoothd` remplacés par des variables ;
- verrou de `serve` tenu par le test.

Les tests vérifient : aucune écriture (taille, `mtime`, absence de `-wal`/`-shm` créés), délai
global (collecteur bloqué → indisponible en moins d'une seconde), largeurs de 40 à 200 colonnes,
JSON rétrocompatible, masquage, absence de numéro et de texte, modèle d'animation (fin sur
instantané, plancher, plafond, touche).

**Target Platform**: Linux (amd64, arm64, armv7), BlueZ 5.

**Project Type**: CLI Go, un seul paquet `main` à la racine.

**Performance Goals**: moins d'une seconde au total, animation comprise (SC-001). Collecte
≤ 800 ms, rendu de l'ordre de la milliseconde.

**Constraints**:
- aucun contact avec le téléphone, aucun port, aucune écriture (FR-003, FR-004) ;
- code de sortie toujours 0 ;
- largeur du terminal respectée ;
- pas de couleur hors terminal ni avec `NO_COLOR`.

**Scale/Scope**: une commande existante réécrite :
- `about.go` : collecte, rendu, logo ;
- petites méthodes dans `obex.go`/`demo_phone.go` ;
- factorisations dans `main.go`/`demo.go` ;
- tests, README.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principe | Vérification | Statut |
|---|---|---|
| I. Local et Bluetooth uniquement | Lecture des propriétés BlueZ en cache, sans session MAP. Aucun port ouvert ni joint : le service est détecté par son verrou (R6). Pas de télémétrie. | ✅ |
| II. Données personnelles protégées | Comptes seulement, jamais de numéro, de texte ni de contact (FR-011, R11). Chemin en `~`. `--mask` pour le nom du téléphone, l'utilisateur et la machine. Tests et exemples fictifs. Aucune écriture, donc modes de fichiers inchangés. | ✅ |
| III. Envoi sûr | Aucun envoi. | ✅ (sans objet) |
| IV. Tests sans effet réel | Bases temporaires, `fakePhone`, chemins système injectés. Le test réel (téléphone appairé) est manuel et en lecture seule. | ✅ |
| V. CLI simple et stable | Sortie standard, messages français avec conseils, code 0 (2 en cas d'usage). `version` et champs JSON existants inchangés. Aucune dépendance nouvelle. | ✅ |
| VI. Envoi dès que possible | Sans objet : aucune file modifiée. | ✅ (sans objet) |

Réévaluation après la phase 1 : le design (R1–R11, contrat, modèle) ne viole aucun principe. La
table « Complexity Tracking » est donc vide.

## Project Structure

### Documentation (this feature)

```text
specs/016-about-fastfetch/
├── plan.md              # ce fichier
├── research.md          # R1–R11
├── data-model.md        # instantané et parties
├── quickstart.md        # scénarios de validation
├── contracts/
│   └── cli.md           # sortie texte, JSON, aide
├── checklists/
│   └── requirements.md
└── tasks.md             # /speckit-tasks
```

### Source Code (repository root)

```text
about.go               # newAboutCmd réécrite, rendu fastfetch, grand logo, animation pilotée
                       # par l'instantané ; versionText et newVersionCmd inchangés
about_snapshot.go      # nouveau : snapshot, parties, collectSnapshot (R1), lecture
                       # système (R5), base (R2), service (R6), version BlueZ (R4),
                       # probeBuses : obexd, bus et démon D-Bus, godbus (R4b)
about_test.go          # tests étendus (rendu, JSON, masquage, largeurs, animation)
about_snapshot_test.go # nouveau : collecte (base absente, vieux schéma, délai, verrou serve,
                       # sans écriture)
obex.go                # dbusPhone.bluetoothInfo (un GetManagedObjects : Adapter1, Device1, Battery1)
demo_phone.go          # simPhone.bluetoothInfo (adaptateur et téléphone fictifs)
cli_test.go            # fakePhone.bluetoothInfo facultatif
demo.go                # openReadOnly(path) factorisé depuis isDemoDB
main.go                # storePath() factorisé depuis defaultStore
README.md              # section about mise à jour (FR-014)
```

**Structure Decision**: on garde le paquet unique à la racine, comme les features 001–015. La
collecte va dans un nouveau fichier `about_snapshot.go` pour que `about.go` garde le rendu et
l'animation. Les autres fichiers ne reçoivent que de petites factorisations, sans changement de
comportement.

## Complexity Tracking

Aucune violation à justifier.
