# Implementation Plan: SMS reçus en direct (`inbox list --follow` et fichier `inbox.file`)

**Branch**: `030-inbox-live` | **Date**: 2027-01-02 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/030-inbox-live/spec.md`

## Summary

- `bsms inbox list --follow` affiche les SMS retenus par le filtre (les plus anciens d'abord,
  une ligne chacun, comme `inbox fetch --watch`), puis suit la base : il se réveille sur les
  événements `sms_received` du journal (le suiveur de `events --follow` : cloche, inotify,
  relecture chaque seconde) et relit les SMS d'identifiant supérieur au dernier affiché.
- `inbox fetch --watch` prend un verrou `<db>.watch.lock` ; `--follow` avertit sur stderr quand
  ni ce verrou ni celui de `serve` ne sont tenus, ou que la réception est désactivée.
- Le réglage `inbox.file` (chemin absolu, `~` développé à l'enregistrement) fait ajouter par
  `fetcher.run`, juste après l'enregistrement d'un SMS nouveau, l'objet `inbox list --json` en
  une ligne, d'un seul `write` en `O_APPEND`, fichier ouvert à chaque SMS (suit logrotate).
  Un échec donne `inbox_file_failed` (une fois par relève) et un avertissement sur stderr pour
  `inbox fetch`.

## Technical Context

**Language/Version**: Go (module existant), `CGO_ENABLED=0`

**Primary Dependencies**: aucune nouvelle (cobra, modernc sqlite, x/sys/unix existants)

**Storage**: SQLite existant, aucun changement de schéma ; un fichier JSON Lines optionnel

**Testing**: `go test` (paquet `main`), téléphone simulé, `HOME`/`XDG_DATA_HOME` temporaires

**Target Platform**: Linux (inotify), macOS/BSD sans inotify : relecture chaque seconde

**Project Type**: CLI + serveur local (paquet unique à la racine)

**Performance Goals**: nouveau SMS affiché en < 2 s (réveil immédiat, sinon relecture 1 s)

**Constraints**: ne marque rien lu ; `--follow` ne relève pas ; le fichier n'est jamais réécrit

**Scale/Scope**: quelques SMS par relève ; une requête indexée (`id > ?`) par réveil

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principe | Vérification | État |
|---|---|---|
| I. Local et Bluetooth | aucun port ni réseau ; le fichier est local | ✅ |
| II. Données protégées | fichier désactivé par défaut, 0600, dossier 0700 ; `inbox_file_failed` sans numéro ni texte ; `--mask` respecté à l'affichage | ✅ |
| III. Envoi sûr | aucune incidence sur l'envoi ; l'écriture du fichier ne fait jamais échouer la relève | ✅ |
| IV. Tests sans effet réel | base et fichier temporaires, téléphone simulé | ✅ |
| V. CLI simple et stable | une option et un réglage, aucune commande nouvelle ; codes 0 (Ctrl-C), 2 (`--until` avec `--follow`, chemin relatif) ; messages en français | ✅ |
| VI. Envoi dès que possible | `--follow` lit seulement ; aucune attente ajoutée à la relève | ✅ |
| Migrations versionnées | aucun changement de schéma | ✅ |
| README dans le même changement | section réception, réglages, skill | ✅ prévu |

Re-check après Phase 1 : inchangé, aucun écart.

## Project Structure

### Documentation (this feature)

```text
specs/030-inbox-live/
├── spec.md
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/cli.md
└── tasks.md
```

### Source Code (repository root)

```text
inbox_cli.go          # inbox list --follow
inbox_fetch_cli.go    # verrou de fetch --watch ; printNewReceived partagé
inbox_fetch.go        # fetcher.run : ajout au fichier inbox.file
inbox_file.go         # (nouveau) appendInboxFile, réglage inbox.file
inbox_file_test.go    # (nouveau)
inbox_cli_test.go     # tests de --follow
contacts.go           # knownSettings + normalisation (~) dans setSetting
contacts_cli.go       # aide et complétion de config
about_snapshot.go     # inbox.file dans bsms about
journal.go            # événement inbox_file_failed
openapi.json          # enum des événements (+ about si exposé)
README.md, skills/bsms/SKILL.md
```

**Structure Decision**: paquet unique existant ; un seul fichier nouveau pour le fichier JSON Lines.

## Complexity Tracking

Aucun écart à justifier.
