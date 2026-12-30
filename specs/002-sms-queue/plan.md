# Implementation Plan: File d'attente de SMS avec TTL et priorité

**Branch**: `002-sms-queue` | **Date**: 2026-12-31 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `specs/002-sms-queue/spec.md`

## Summary

Ajouter à `bsms` une file d'attente locale durable (SQLite Go pur, `~/.config/bsms/bsms.db`) :
`send --queue` enregistre sans Bluetooth, `queue poll [--watch]` envoie un par un par
priorité absolue (`urgent` > `high` > `low`, puis FIFO, ordre relu avant chaque SMS), avec TTL,
DLQ et rejeu, et rappel à la mise en file d'un `urgent`. Un verrou `flock` garantit un seul
transfert Bluetooth à la fois sur la machine, `send` immédiat compris. Le moteur de file est
écrit à la main (une table, quelques requêtes) plutôt que repris de River (hsms).

## Technical Context

**Language/Version**: Go 1.27 (module `github.com/adriens/bsms`, `go 1.27.5`)

**Primary Dependencies**: existantes (cobra, fang, lipgloss, godbus) + **`modernc.org/sqlite` v1.64.0** (nouvelle, justifiée en [research.md](./research.md) R1)

**Storage**: SQLite, `$XDG_CONFIG_HOME/bsms/bsms.db` (surcharge `BSMS_DB`), WAL, dossier `0700`, fichiers `0600`, migrations versionnées

**Testing**: `go test` ; base temporaire (`t.TempDir()`) et téléphone simulé (interface `phone` existante) ; horloge injectable pour TTL/purge

**Target Platform**: Linux avec BlueZ et `bluez-obexd` (inchangé)

**Project Type**: CLI mono-binaire

**Performance Goals**: mise en file < 1 s (SC-005) ; envoi < 1 min après retour du téléphone en continu (SC-006, plafond de relance 30 s)

**Constraints**: `CGO_ENABLED=0` (binaire statique) ; un transfert Bluetooth à la fois ; journaux sans numéro ni texte ; codes 0–3 inchangés, 4 ajouté ; aucune relance d'un résultat inconnu

**Scale/Scope**: usage personnel ; quelques centaines de SMS au plus dans la base ; +~900 lignes de Go

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principe | Vérification | État |
|----------|--------------|------|
| I. Local et Bluetooth uniquement | base locale, aucun port ni service réseau, sondage de fichier local | ✅ |
| II. Données protégées | SQLite sous `~/.config/bsms`, `0700`/`0600` (y compris `-wal`/`-shm`) ; journaux de `--watch`, étapes `--verbose` des commandes `queue` et causes d'erreur sans numéro ni texte (identifiant `#id` seulement) ; exemples et tests avec numéros fictifs `+687000xxx` | ✅ |
| III. Envoi sûr (NN) | validations de `send` à la mise en file ; `unknown` final, jamais relancé (orphelins `sending` → `unknown`) ; numéro affiché à la mise en file et dans `list`/`history`/`dlq` (résultats demandés, permis par II), jamais dans les journaux ; « accepté par le téléphone », jamais « livré » | ✅ |
| IV. Tests sans effet réel (NN) | téléphone simulé, base `t.TempDir()`, `BSMS_DB` dans le quickstart ; envoi réel seulement manuel et accepté | ✅ |
| V. CLI simple et stable | stdout résultats / stderr erreurs et rappels ; messages français avec action ; 0–3 inchangés ; **code 4 ajouté** (FR-014) ; une dépendance justifiée (R1, R2) | ✅ (voir Complexity Tracking) |
| Contraintes techniques | migration versionnée dès la v1 du schéma | ✅ |
| Qualité | `gofmt`, `go vet`, `go test` ; README mis à jour dans le même changement | ✅ |

Re-vérification post-design : ✅ inchangé ([data-model.md](./data-model.md), [contracts/](./contracts/)).

## Project Structure

### Documentation (this feature)

```text
specs/002-sms-queue/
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
store.go           # NOUVEAU : ouverture SQLite (droits, WAL), migrations, requêtes (enqueue,
                   #   claim, finish, list, history, dlq, cancel, priority, replay, purge, expire)
queue.go           # NOUVEAU : passe (verrou, session unique, boucle claim/send), watch
                   #   (relance 1 s→30 s, sondage 2 s), journal d'événements, parsing TTL/priorité
lock.go            # NOUVEAU : verrou de transfert flock(2) dans $XDG_RUNTIME_DIR/bsms (indépendant
                   #   de BSMS_DB), attente bornée par contexte
queue_cli.go       # NOUVEAU : commandes `queue list|history|dlq|poll|cancel|priority|replay`
cli.go             # MODIFIÉ : `send --queue/--ttl/--priority`, verrou autour de `send`,
                   #   délai par étape pour `queue poll`, aide (code 4, variables)
output.go          # MODIFIÉ : erreur « SMS en attente » → code 4, rendus humains/JSON de la file
main.go            # MODIFIÉ : SIGTERM ajouté à WithNotifySignal, fabrique de store
store_test.go, queue_test.go, lock_test.go, queue_cli_test.go   # NOUVEAUX
cli_test.go        # MODIFIÉ : send --queue, combinaisons d'options interdites
README.md          # MODIFIÉ : file, priorités, TTL, DLQ, rejeu, service systemd utilisateur
go.mod / go.sum    # modernc.org/sqlite
```

**Structure Decision**: on garde le package `main` plat à la racine (choix de 001). La base
n'est ouverte que par les commandes qui en ont besoin (`send --queue`, `queue …`) ; `send`,
`check` et `devices` restent sans base. `newRootCmd` reçoit une fabrique de store (comme
`newPhone`) pour injecter une base temporaire et une horloge dans les tests.

## Complexity Tracking

| Écart | Pourquoi | Alternative plus simple rejetée |
|-------|----------|--------------------------------|
| Nouvelle dépendance `modernc.org/sqlite` | durabilité et transactions multi-processus (SC-001, SC-004), base SQLite imposée par la constitution II | fichier JSON + verrou : pas de transactions, corruption possible ; `mattn/go-sqlite3` : cgo, casse le binaire statique |
| Code de sortie 4 (ajout à 0–3) | FR-014 : un script doit distinguer « SMS encore en attente » d'un échec | réutiliser 1 : confond téléphone absent (normal) et vraie erreur ; 0–3 gardent leur sens |
