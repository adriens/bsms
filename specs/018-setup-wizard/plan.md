# Implementation Plan: Assistant d'installation (`bsms setup`)

**Branch**: `018-setup-wizard` | **Date**: 2027-01-01 | **Spec**: [spec.md](./spec.md)

## Summary

Nouvelle commande `bsms setup` qui vérifie, dans l'ordre, les 9 conditions d'une installation
réussie (service Bluetooth, obexd, adaptateur, allumage, téléphone, accès aux messages annoncé,
confiance, connexion, test d'accès). Elle s'arrête sur la première manquante, affiche la consigne et
revérifie après Entrée. En interactif, elle allume l'adaptateur, recherche les téléphones, appaire
avec un agent BlueZ enregistré comme agent par défaut le temps de la commande (code affiché dans le
terminal, agent du bureau rendu en sortie), marque de confiance et connecte. Sans terminal, elle ne
fait que lire et rapporter. Tout passe par D-Bus/BlueZ : aucun bureau requis, aucun `sudo`.

## Technical Context

**Language/Version**: Go 1.27 (module `github.com/adriens/bsms`), `CGO_ENABLED=0`

**Primary Dependencies**: existantes uniquement : godbus/dbus v5 (export d'objet `Agent1`,
signaux), cobra, fang, lipgloss v2, bibliothèque standard.

**Storage**: aucune écriture. La base n'est ouverte, si elle existe, que pour refuser une base de
démo (`refuseDemo`, lecture seule).

**Testing**: `go test`, avec un faux Bluetooth implémentant l'interface optionnelle `btSetup`
(research R11), `interactive` et stdin remplacés, `probes` pour os-release et les unités systemd.

**Target Platform**: Linux (amd64, arm64, armv7), BlueZ 5 ; tout bureau ou aucun.

**Project Type**: CLI Go, un seul paquet `main` à la racine.

**Performance Goals**: installation déjà faite : moins de 15 s (SC-003) ; nouvel appairage : moins
de 3 minutes avec l'utilisateur (SC-001).

**Constraints**:
- aucun SMS, aucun message lu ou modifié, aucune écriture base/journal ;
- jamais de `sudo` ni d'installation ;
- noms et adresses des voisins hors de toute trace (R6) ;
- recherche arrêtée, appairage annulé et agent retiré en toute sortie (R7).

**Scale/Scope**: `setup.go` (commande, parcours, rendu), `setup_bluez.go` (D-Bus : état, allumage,
recherche, agent, appairage, confiance, connexion, suppression), `setup_test.go`, partage de
`compatAccessHint`, README, aide.

## Constitution Check

| Principe | Vérification | État |
|---|---|---|
| I. Local et Bluetooth uniquement | BlueZ via D-Bus, aucun port, aucun réseau | ✓ |
| II. Données personnelles | noms/adresses voisins seulement à l'écran, pas dans `--verbose` ni fichiers ; MAC masquées en mode masqué ; rien en base | ✓ |
| III. Envoi sûr | aucun envoi | ✓ |
| IV. Tests sans effet réel | faux `btSetup`, faux téléphone ; validation réelle manuelle (quickstart) | ✓ |
| V. CLI simple et stable | stdout résultat, stderr questions/erreurs, français avec consignes, codes 0/1/2, aucune dépendance nouvelle | ✓ |
| VI. Envoi dès que possible | non concerné | ✓ |
| Contraintes techniques | Go, BlueZ, obexd, D-Bus ; pas de schéma modifié | ✓ |
| Qualité | cycle Spec Kit, gofmt/vet/test, README dans le même changement | ✓ |

Réévaluation après conception : aucun écart.

## Project Structure

### Documentation (this feature)

```text
specs/018-setup-wizard/
├── spec.md
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/cli.md
├── checklists/requirements.md
└── tasks.md            # /speckit-tasks
```

### Source Code (repository root)

```text
setup.go          # newSetupCmd, parcours, conditions, consignes, rendu texte/JSON, setupError
setup_bluez.go    # dbusPhone : setupState, powerOn, discover, pair (+ agent Agent1), trust, connect, remove
setup_test.go     # faux btSetup, scénarios des 4 parcours et cas limites
cli.go            # enregistrement de newSetupCmd
output.go         # JSON d'erreur pour setupError
compat.go         # compatAccessHint réutilisé
README.md         # « Appairer le téléphone » : bsms setup recommandé
```

**Structure Decision**: paquet `main` unique comme le reste du projet ; la partie D-Bus est isolée
dans `setup_bluez.go` derrière l'interface `btSetup` pour que le parcours soit entièrement testable.

## Complexity Tracking

Aucun écart à justifier.
