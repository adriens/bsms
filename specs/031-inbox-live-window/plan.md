# Implementation Plan: Fenêtre de déclenchement des SMS rattrapés (`inbox.live_window`)

**Branch**: `031-inbox-live-window` | **Date**: 2027-01-02 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/031-inbox-live-window/spec.md`

## Summary

- Nouveau réglage `inbox.live_window` (défaut 24h, 0 = toujours, sinon 1h à 365d), lu dans
  `inboxConfig` comme les autres réglages `inbox.*`.
- `fetcher.run` calcule pour chaque nouveau SMS `late = window > 0 && now − reçu > window`
  et l'enregistre par `saveReceived(…, late)`. `insertReceived` reste l'enveloppe `late=false`
  (signature inchangée pour les tests existants).
- Un SMS `late` : pas d'événement `sms_received`, `meshRoute` s'arrête après la protection STOP
  (plus de transfert ni de réponse), pas de ligne `inbox.file`. Il est rangé, non lu, marqué
  STOP si besoin, comme tout autre.
- Fin de relève : un événement `inbox_late` (info) si au moins un SMS `late`, `count` = nombre,
  `cause` = fenêtre et âge du plus ancien ; consigné dans le même `defer` que
  `inbox_file_failed`.
- `about` (humain et JSON) montre la fenêtre si elle diffère du défaut ; aide, exemple et
  complétion de `config` ; README et skill.

## Technical Context

**Language/Version**: Go (module existant), `CGO_ENABLED=0`

**Primary Dependencies**: aucune nouvelle

**Storage**: SQLite existant, aucun changement de schéma (un réglage de plus dans `setting`)

**Testing**: `go test` (paquet `main`), téléphone simulé, horloge de test

**Target Platform**: Linux, macOS

**Project Type**: CLI + serveur local (paquet unique à la racine)

**Performance Goals**: aucun coût mesurable (une comparaison de dates par SMS)

**Constraints**: la récupération n'est jamais limitée ; fenêtre 0 = comportement d'avant

**Scale/Scope**: jusqu'à 200 SMS par relève

## Constitution Check

| Principe | Vérification | État |
|---|---|---|
| I. Local et Bluetooth | rien de nouveau côté réseau | ✅ |
| II. Données protégées | `inbox_late` sans numéro ni texte | ✅ |
| III. Envoi sûr | aucune incidence sur l'envoi ; protection STOP mesh conservée | ✅ |
| IV. Tests sans effet réel | téléphone simulé, horloge de test | ✅ |
| V. CLI simple et stable | un réglage, un événement ; code 2 sur valeur invalide ; français | ✅ |
| VI. Envoi dès que possible | inchangé | ✅ |
| Migrations versionnées | aucun changement de schéma | ✅ |
| README dans le même changement | section réception, réglages, skill | ✅ prévu |

Re-check après Phase 1 : inchangé.

## Project Structure

### Documentation (this feature)

```text
specs/031-inbox-live-window/
├── spec.md, plan.md, research.md, data-model.md, quickstart.md, tasks.md
├── contracts/cli.md
└── checklists/requirements.md
```

### Source Code (repository root)

```text
inbox.go            # réglage, parse, inboxConfig.LiveWindow, saveReceived(late)
mesh_route.go       # meshRoute(…, late) : s'arrête après la protection STOP
inbox_fetch.go      # late par SMS, pas d'inbox.file, inbox_late en fin de relève
journal.go          # événement inbox_late ; journal_test.go : compte
openapi.json        # enum des événements
contacts.go         # knownSettings ; contacts_cli.go : aide, exemple, complétion
about_snapshot.go   # inboxInfo.LiveWindow ; about_render.go
README.md, skills/bsms/SKILL.md
*_test.go           # inbox_fetch_cli_test.go / inbox_test.go : nouveaux tests
```

**Structure Decision**: paquet unique existant, aucun fichier nouveau hors tests.

## Complexity Tracking

Aucun écart.
