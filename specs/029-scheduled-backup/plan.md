# Implementation Plan: Sauvegardes programmées et copie à chaque nouvelle version

**Branch**: `029-scheduled-backup` | **Date**: 2027-01-02 | **Spec**: [spec.md](./spec.md)

## Summary

Deux protections automatiques de la base, sans nouvelle dépendance ni migration :

1. **Copie de version** (P1) : à l'ouverture de la base, si la version de bsms diffère de celle
   enregistrée (`bsms.version` dans `setting`), une copie `-version-<ancienne>-vers-<nouvelle>`
   est faite avant toute écriture, sous un verrou `flock`, puis la version est enregistrée. Elle
   remplace la copie d'avant migration quand les deux s'appliquent ; son échec fait échouer la
   commande sans toucher la base.
2. **Copies programmées** (P2, P3) : `bsms serve` vérifie au démarrage puis chaque minute si la
   plus récente copie est antérieure au dernier créneau de `backup.schedule` (cron, défaut
   `0 */3 * * *`) ; si oui, copie `-auto` par une connexion en lecture seule, puis rotation. La
   même règle fait le rattrapage, la sortie de veille et la prise en compte d'un nouveau réglage.

La rotation `backup.keep` (défaut relevé de 10 à 56) ignore les copies de version et d'avant
migration, qui ont la leur (5 plus récentes).

## Technical Context

**Language/Version**: Go (version du `go.mod`), `CGO_ENABLED=0`
**Primary Dependencies**: aucune nouvelle ; `modernc.org/sqlite` (existant) pour `VACUUM INTO`,
`syscall.Flock` via `acquireLock` (existant)
**Storage**: SQLite existant ; table `setting` (réglages `backup.schedule`, interne
`bsms.version`) ; fichiers datés dans `$XDG_DATA_HOME/bsms/backups` (0700 / 0600)
**Testing**: `go test ./...` ; `XDG_DATA_HOME` temporaire, horloge et `version` fixées, période
de vérification raccourcie
**Target Platform**: Linux (BlueZ), comme le reste de bsms
**Project Type**: CLI + service local (`bsms serve`), paquet `main` unique
**Performance Goals**: une copie programmée ne retarde pas un envoi de plus de 2 s (SC-004) ;
vérification de calendrier négligeable (une fois par minute)
**Constraints**: aucune écriture avant la copie de version ; aucune copie pour la démo ni pour
une version `dev` ; aucun port, aucun réseau
**Scale/Scope**: bases de quelques Mo à quelques centaines de Mo ; 56 + 5 copies par défaut

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principe | Vérification | État |
|---|---|---|
| I. Local et Bluetooth | copies locales uniquement, aucun port ni réseau | ✅ |
| II. Données protégées | dossier 0700, copies 0600 (mécanisme existant) ; `backup_failed` sans chemin personnel ni SMS | ✅ |
| III. Envoi sûr | aucune incidence sur l'envoi | ✅ |
| IV. Tests sans effet réel | `XDG_DATA_HOME` et `HOME` temporaires, aucune vraie base ni téléphone | ✅ |
| V. CLI simple et stable | messages en français avec quoi faire ; codes 1 (copie de version impossible) et 2 (cron invalide) ; **aucune dépendance** (analyseur cron maison, R1) | ✅ |
| VI. Envoi dès que possible | copie par connexion séparée en lecture seule, sans bloquer la file (R3) | ✅ |
| Migrations versionnées | aucun changement de schéma | ✅ |
| README dans le même changement | section sauvegarde, réglages, alertes (README et `docs/supervision.md`) | ✅ prévu |

Re-check après Phase 1 : inchangé, aucun écart.

## Project Structure

### Documentation (this feature)

```text
specs/029-scheduled-backup/
├── plan.md
├── research.md          # R1–R10
├── data-model.md        # réglages, nom des copies, événements
├── quickstart.md        # validation de bout en bout
├── contracts/cli.md     # config, backup --help, messages, serve
└── tasks.md             # /speckit-tasks
```

### Source Code (repository root)

```text
cron.go            # nouveau : parseSchedule, (schedule).prev, validation
cron_test.go       # nouveau : table valides / invalides / prev
backup.go          # defaultBackupKeep 56 ; tags, rotation séparée ; copie de version ; copie programmée en lecture seule
backup_test.go     # rotation 56 / 5, copie de version (unique, échec, démo, dev, inconnue)
store.go           # migrate() : copie de version avant migration, version enregistrée, événement
serve.go           # boucle de vérification (backupCheckEvery), événements, logs
serve_test.go      # copies programmées, off, rattrapage, envoi non bloqué
contacts.go        # knownSettings : backup.schedule
contacts_cli.go    # aide de bsms config
journal.go         # événement backup_failed
logs.go            # rendu de backup_failed
README.md, docs/supervision.md, skills/bsms/SKILL.md (si concerné)
```

**Structure Decision**: paquet `main` unique à la racine, comme tout bsms ; un seul nouveau
fichier (`cron.go`) pour l'analyseur, testable seul.

## Complexity Tracking

Aucun écart à justifier.
