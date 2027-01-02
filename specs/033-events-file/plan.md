# Implementation Plan: Journal d'événements en fichier JSON Lines (`events.file`)

**Branch**: `033-events-file` | **Date**: 2027-01-02 | **Spec**: [spec.md](./spec.md)

## Summary

Réglage `events.file` : chaque événement du journal, produit après l'activation, est ajouté au
fichier sur une ligne JSON (l'objet de `bsms events --json`). Le fichier n'est pas écrit
pendant l'insertion de l'événement mais **recopié depuis la table `event`** par un « vidage »
qui suit un curseur gardé en base :

- après chaque commit qui a produit des événements (`store.committed`), dans tout processus ;
- toutes les 30 s dans `serve`, pour rattraper après un échec sans nouvelle activité.

Le vidage se fait dans une transaction d'écriture SQLite (`BEGIN IMMEDIATE`, déjà le mode de la
base) : un seul processus vide à la fois, donc ordre des `seq` et pas de doublon. Avant
d'écrire, il relit la dernière ligne du fichier : si elle porte un `seq` au-delà du curseur
(arrêt entre l'écriture et le commit), il avance le curseur. Échec : événement
`events_file_failed` une fois par série, stderr, jamais d'erreur pour l'action en cours.

## Technical Context

**Language/Version**: Go (version du `go.mod`), `CGO_ENABLED=0`, paquet `main` unique à la racine

**Primary Dependencies**: existantes uniquement (modernc SQLite, cobra) ; aucune nouvelle

**Storage**: SQLite local ; migration 15 : table `events_file` (une ligne : chemin, dernier
`seq` écrit, erreur en cours)

**Testing**: `go test` (tests CLI avec `newTestEnv`, horloge simulée, fichiers en `t.TempDir()`),
`TMPDIR=~/.cache/b28/tmp go test -count=1 .`

**Target Platform**: Linux (poste, Raspberry Pi), service systemd utilisateur

**Project Type**: CLI + TUI + API locale (binaire unique)

**Performance Goals**: ligne écrite < 2 s après l'événement (en pratique au commit) ; vidage
par lots de 500 événements ; rattrapage de 10 000 événements sans bloquer l'envoi plus d'1 s
par lot

**Constraints**: aucune donnée personnelle (les événements n'en ont déjà pas) ; fichier 0600,
dossier 0700 ; aucun effet sur l'action en cours ; base ouverte en lecture seule : rien

**Scale/Scope**: quelques événements par minute en régime normal, pics de quelques milliers
(rattrapage, import)

## Constitution Check

| Principe | Vérification | Statut |
|---|---|---|
| I. Local et Bluetooth uniquement | fichier local, aucun réseau | ✅ |
| II. Données personnelles protégées | le journal n'a ni numéro, ni texte, ni alias, ni adresse ; fichier 0600, dossier 0700 | ✅ |
| III. Envoi sûr | un échec du fichier ne change ni l'envoi ni son état ; le vidage suit le commit | ✅ |
| IV. Tests sans effet réel | fichiers en `t.TempDir()`, téléphone simulé | ✅ |
| V. CLI simple et stable | un réglage de plus, `bsms config set` ; codes 0/1/2 inchangés | ✅ |
| VI. Envoi dès que possible | le vidage prend le verrou d'écriture au plus le temps d'un lot | ✅ |

Re-vérifié après la conception : aucune violation.

## Project Structure

### Documentation (this feature)

```text
specs/033-events-file/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/cli.md
└── tasks.md          # /speckit-tasks
```

### Source Code (repository root)

```text
events_file.go         # nouveau : réglage, migration 15, flushEventsFile, tail du fichier
events_file_test.go    # nouveau
journal.go             # committed → vidage ; événements events_file_failed, events_file_missed
contacts.go            # validation du réglage, refus du même chemin qu'inbox.file, curseur à l'activation
store.go               # migration ajoutée à migrations
serve.go               # vidage périodique (30 s)
about_snapshot.go, about_render.go, api.go   # état du fichier (about, /health)
openapi.json, README.md, skills/bsms/SKILL.md
```

**Structure Decision**: paquet `main` unique, un fichier par fonctionnalité, comme `inbox_file.go`.

## Complexity Tracking

Aucune violation à justifier.
