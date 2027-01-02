---
description: "Tâches de la 029 : sauvegardes programmées et copie à chaque nouvelle version"
---

# Tasks: Sauvegardes programmées et copie à chaque nouvelle version

**Input**: `specs/029-scheduled-backup/` (plan.md, spec.md, research.md, data-model.md, contracts/cli.md, quickstart.md)

**Tests**: demandés par la constitution (IV) : chaque comportement a son test, avec
`XDG_DATA_HOME` et `HOME` temporaires, horloge et `version` fixées. Lancer
`TMPDIR=~/.cache/b28/tmp go test ./...` (le `/tmp` local est presque plein).

## Format: `[ID] [P?] [Story] Description`

## Phase 1: Setup

Rien à initialiser : paquet `main` existant, aucune dépendance.

## Phase 2: Foundational (bloque toutes les histoires)

- [X] T001 Ajouter les tags de copie (`auto`, `avant-migration`, `avant-restauration`, préfixe `version-`) en constantes, une fonction `versionTag(old, new)` (minuscules, tout caractère hors `[a-z0-9]` → `-`, ancienne vide → `inconnue`, research.md R7) et une fonction qui donne la nature d'une copie depuis son nom, dans backup.go
- [X] T002 Séparer la rotation dans `rotateBackups` : `backup.keep` ne compte que les copies sans tag, `auto` et `avant-restauration` ; les copies `version-…` et `avant-migration` sont gardées à 5 (les plus récentes), research.md R7, data-model.md `backup.keep`.Portée, dans backup.go
- [X] T003 Passer `defaultBackupKeep` de 10 à 56 (data-model.md `backup.keep`.Défaut) dans backup.go ; adapter l'aide de `backup.keep` dans contacts_cli.go et les replis de metrics.go
- [X] T004 Ajouter l'événement `backup_failed` (niveau erreur) à `eventNames` et `eventKinds` dans journal.go, et son rendu dans logs.go (data-model.md Événements.`backup_failed`)
- [X] T005 [P] Tests de T001–T003 dans backup_test.go : `versionTag` (`0.42.0` → `0-42-0`, vide → `inconnue`, `v1.0-rc1`), noms reconnus par `listBackups`, rotation 56 ordinaires + 5 de version/migration, aucune copie de version supprimée par `backup.keep`

**Checkpoint**: `go test` passe ; rotation et noms prêts pour les trois histoires.

## Phase 3: User Story 1 - Copie à chaque nouvelle version (P1) 🎯 MVP

**Goal**: toute base existante ouverte par une nouvelle version est copiée avant toute écriture.

**Independent Test**: quickstart.md §1 ; base ouverte avec `version=0.42.0` puis `0.43.0` → une
seule copie `-version-0-42-0-vers-0-43-0.db`, base intacte si la copie échoue.

- [X] T006 [US1] Lire et écrire le réglage interne `bsms.version` (data-model.md Setting `bsms.version`.Nom/Valeur, hors de `knownSettings`, comme `demoSetting` de demo.go) dans store.go
- [X] T007 [US1] Dans `migrate()` de store.go : si la base existe (schéma > 0), que la version courante n'est pas `dev` et diffère de `bsms.version` (absente = `inconnue`), prendre `acquireLock` sur `<base>-version.lock` à côté de la base, relire la version sous le verrou, faire la copie `versionTag` par `createDatedBackup`, puis migrer et enregistrer la version (data-model.md Setting `bsms.version`.Écrite/Jamais écrite ; research.md R4–R6)
- [X] T008 [US1] Remplacer la copie `avant-migration` par la copie de version quand les deux s'appliquent ; garder la priorité de `backupBeforeMerge` (merge.go) ; base neuve : enregistrer la version sans copie ; base de démo : rien (research.md R6, R10), dans store.go
- [X] T009 [US1] Échec de la copie de version : `openStore` renvoie une erreur en français avec la cause et quoi faire (contracts/cli.md), code 1, base non modifiée ; enregistrer `backup_done` une fois la base ouverte, dans store.go
- [X] T010 [P] [US1] Tests dans backup_test.go : copie unique au changement de version, aucune à la réouverture, base neuve, démo, `dev`, version inconnue, migration + version = une seule copie, échec (dossier non inscriptible) → erreur et `bsms.version` inchangée, deux ouvertures concurrentes → une seule copie

**Checkpoint**: US1 livrable seule (MVP).

## Phase 4: User Story 2 - Calendrier réglable (P2)

**Goal**: `serve` copie la base à chaque créneau de `backup.schedule`.

**Independent Test**: quickstart.md §2 ; `config set backup.schedule "*/1 * * * *"` puis
`serve` → une copie `-auto` par minute, expression invalide refusée avec exemples.

- [X] T011 [P] [US2] Créer cron.go : `parseSchedule` (5 champs, `*`, `n`, `a-b`, `*/n`, `a-b/n`, listes, `@hourly`, `@daily`, `@weekly`, `off`, jour de semaine 0–7, règle OU jour du mois / jour de semaine) et `(schedule).prev(t)` en heure locale, bornée à 5 ans (research.md R1, R2 ; data-model.md Setting `backup.schedule`.Valeurs/Validation)
- [X] T012 [P] [US2] Tests table dans cron_test.go : expressions valides et invalides (hors bornes, pas nul, plage inversée, 4 ou 6 champs), `prev` sur créneaux ordinaires, fin de mois, 29 février, changement d'heure
- [X] T013 [US2] Ajouter `backup.schedule` à `knownSettings` dans contacts.go, avec validation par `parseSchedule` et défaut `0 */3 * * *` (data-model.md Setting `backup.schedule`.Défaut) ; aide et liste des réglages dans contacts_cli.go, message d'erreur avec exemples (contracts/cli.md)
- [X] T014 [US2] Copie programmée dans backup.go : ouvrir une connexion séparée en lecture seule, `VACUUM INTO` vers un nom `-auto`, fermer, puis `rotateBackups` (research.md R3)
- [X] T015 [US2] Boucle dans serve.go (modèle du nettoyage, var `backupCheckEvery` = 1 min) : au démarrage puis à chaque tour, relire `backup.schedule` (data-model.md Setting `backup.schedule`.Lecture), sauter si `off` ou démo, copier si la plus récente copie est antérieure à `prev(now)` ; succès → `backup_done`, échec → `backup_failed` + `logs.warn(scrubNumbers(…))` sans arrêter `serve` (research.md R2, R9)
- [X] T016 [US2] Tests dans serve_test.go : copie au créneau, `off`, changement de réglage pris en compte sans redémarrage, échec journalisé sans arrêt, envoi non retardé de plus de 2 s pendant une copie (SC-004)

**Checkpoint**: US1 + US2 fonctionnent ensemble.

## Phase 5: User Story 3 - Rattrapage (P3)

**Goal**: après un arrêt ou une veille, une copie est faite dès la reprise si un créneau a été manqué.

**Independent Test**: quickstart.md §3 ; dernière copie vieille de 5 h avec le défaut → copie
`-auto` dans la minute qui suit le démarrage ; copie récente → aucune.

- [X] T017 [US3] Vérifier dans serve.go que la vérification du démarrage et la comparaison des heures murales (`Round(0)`) couvrent le rattrapage et la sortie de veille (research.md R2) ; toutes natures de copies comptent comme « dernière sauvegarde »
- [X] T018 [US3] Tests dans serve_test.go : créneau manqué → une seule copie de rattrapage, copie manuelle récente → aucune, saut d'horloge (veille) → une copie

**Checkpoint**: les trois histoires sont livrées.

## Phase 6: Polish & transverse

- [X] T019 [P] Aide de `bsms backup --help` dans backup.go : natures des copies, calendrier, rotation séparée (contracts/cli.md, FR-018)
- [X] T020 [P] README.md : section sauvegarde (copie de version, `backup.schedule`, défaut 56, rotation des copies de version), liste des réglages, paragraphe d'alerte `bsms_backup_files > bsms_backup_keep + 5` (research.md R8)
- [X] T021 [P] docs/supervision.md : règle `RotationEnPanne` → `bsms_backup_files > bsms_backup_keep + 5`, vérifiée par `promtool check rules`
- [X] T022 [P] skills/bsms/SKILL.md : mentionner `backup.schedule` si la skill parle des sauvegardes (doit passer `TestSkillMatchesCLI`)
- [X] T023 Vérifier `/metrics` et le tableau de bord avec des copies `-auto` et de version (FR-019, SC-006) ; ajuster metrics.go ou web_panels.go seulement si besoin
- [X] T024 `gofmt -l .` vide, `go vet ./...`, `TMPDIR=~/.cache/b28/tmp go test ./...`, puis dérouler quickstart.md

## Dependencies & Execution Order

- Phase 2 (T001–T005) avant toute histoire.
- US1 (T006–T010) ne dépend que de la phase 2.
- US2 : T011–T012 indépendants de US1 ; T013 dépend de T011 ; T014 de T001–T002 ; T015 de T013–T014.
- US3 dépend de T015 (même boucle).
- Phase 6 après les histoires ; T019–T022 en parallèle.

## Parallel Example

```text
T005 (tests backup) ∥ T011 + T012 (cron.go, cron_test.go)
T010 (tests US1)    ∥ T013 (réglage backup.schedule)
T019 ∥ T020 ∥ T021 ∥ T022 (aide, README, supervision, skill)
```

## Implementation Strategy

1. Phase 2 puis US1 : la copie de version protège déjà chaque mise à jour (MVP).
2. US2 : calendrier et copies `-auto`.
3. US3 : rattrapage, essentiellement des tests car la règle de R2 le couvre déjà.
4. Documentation et validation, puis PR ; release seulement sur le go de l'utilisateur.
