# Implementation Plan: Journal d'événements (consigner d'abord, diffuser ensuite)

**Branch**: `015-event-journal` | **Date**: 2027-01-01 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `specs/015-event-journal/spec.md`

## Summary

Chaque fait de `bsms` — quel que soit son déclencheur (CLI, `serve`, API, console, démo) — est
d'abord consigné dans une nouvelle table SQLite `event` (migration 6), en ajout seul, **dans la
même transaction** que le changement d'état qu'il décrit ; il n'est diffusé qu'ensuite. La table
fonctionne comme un « topic » local : `seq INTEGER PRIMARY KEY AUTOINCREMENT` sert d'offset
(jamais réutilisé, ordre des commits garanti par l'écrivain unique de SQLite), chaque lecteur
garde son curseur. Les lecteurs sont réveillés sans polling actif : cloche en mémoire dans le
processus, inotify sur le dossier de la base entre processus (spike : < 1 ms), filet de
relecture d'1 s. Le journal de `serve` et le fil web lisent la table (fin de l'`eventRing` et
de `seedEvents`) ; nouvelles interfaces `bsms events [--follow]`, `GET /events?after=<seq>`
et onglet 7 « journal » de la console. `serve` nettoie l'historique et le journal toutes les
heures (effacement par préfixe de `seq`) et consigne `history_pruned`. La migration reprend une
fois les issues des SMS terminés. Aucune nouvelle dépendance de module (`golang.org/x/sys`
passe d'indirect à direct).

## Technical Context

**Language/Version**: Go 1.27 (module `github.com/adriens/bsms`)

**Primary Dependencies**: existantes (godbus/dbus v5, cobra, fang, lipgloss v2, bubbletea v2,
htmx, modernc SQLite v1.64.0) ; `golang.org/x/sys/unix` (inotify) passe en dépendance directe,
déjà dans `go.sum` (R4)

**Storage**: SQLite locale existante (WAL, `synchronous(FULL)`, une connexion) ; migration 6 :
table `event` + index + reprise (R1, R9, [data-model.md](./data-model.md))

**Testing**: `go test` : bases temporaires, horloge simulée, `fakePhone`/`simPhone` ; tests
d'atomicité (erreur injectée), d'exhaustivité par action et origine (SC-001), du curseur sous
écritures concurrentes (SC-003), de l'absence de données personnelles (SC-004), du réveil
inotify entre deux processus (sous-processus de test) et du filet sans inotify (SC-002), du
nettoyage horaire (SC-007), de la reprise ; benchmark d'envoi avec/sans journal (SC-005) ;
`httptest` pour l'API et le fil web ; console via le modèle bubbletea

**Target Platform**: Linux (inotify), `CGO_ENABLED=0`

**Project Type**: CLI mono-binaire avec démon (`serve`), console (`console`) et démo (`demo`)

**Performance Goals**: diffusion inter-processus < 2 s dans 95 % des cas (visé : < 50 ms avec
inotify, ≤ 1 s sans) ; débit d'envoi ≥ 95 % de l'actuel ; consultation instantanée jusqu'à
~100 000 événements (index `at`, `sms_id`, `ref`, `inbox_id`)

**Constraints**: consigner avant de diffuser (FR-001) ; même transaction (FR-002) ; aucun
numéro, texte, alias, nom de groupe ni adresse Bluetooth dans `event` (FR-004) ; un abonné lent
ne bloque jamais l'envoi (FR-010 : lecteurs asynchrones, cloche non bloquante) ; sorties JSON
existantes inchangées, champs ajoutés seulement (R12) ; messages en français

**Scale/Scope**: ~1 200 lignes de Go + tests ; README ; OpenAPI ; ~20 méthodes du `store`
passées par `st.change`

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principe | Vérification | État |
|----------|--------------|------|
| I. Local et Bluetooth | aucun nouveau port ; `GET /events` sur le serveur existant (boucle locale, même authentification) ; inotify est local | ✅ |
| II. Données protégées | `event` sans numéro, texte, alias, groupe ni adresse (schéma sans colonne pour eux, `scrubNumbers` sur les causes, test SC-004) ; base 0600 inchangée ; effacement par la conservation | ✅ |
| III. Envoi sûr (NN) | aucun envoi ajouté ni relancé ; le journal observe `finish`/`recoverOrphans` sans changer leurs règles ; une erreur de consignation fait échouer le changement entier, jamais un envoi à moitié enregistré | ✅ |
| IV. Tests sans effet réel (NN) | bases temporaires, téléphones simulés ; vérification réelle facultative et avec accord (quickstart §6) | ✅ |
| V. CLI simple et stable | nouvelle commande `events` ; codes 0/1/2 ; JSON existant conservé (champs ajoutés) ; dépendance `x/sys` justifiée (R4 : déjà dans le graphe, pur Go) | ✅ |
| VI. Envoi dès que possible | consignation dans la transaction existante (une insertion) ; diffusion asynchrone ; benchmark SC-005 | ✅ |
| Contraintes | migration versionnée 6, sans perte (reprise en SQL dans la même transaction) | ✅ |
| Qualité | README (section « Journal d'événements »), aide et OpenAPI dans le même changement | ✅ |

Re-vérification post-design : ✅ inchangé ([data-model.md](./data-model.md),
[contracts/](./contracts/)).

## Project Structure

### Documentation (this feature)

```text
specs/015-event-journal/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── cli.md
│   ├── api.md
│   └── console-web.md
└── tasks.md             # /speckit-tasks
```

### Source Code (repository root)

```text
journal.go         # NOUVEAU : catalogue eventKinds (libellé, niveau, icône), st.change / st.record,
                   # insertion (scrubNumbers, 200 car.), lecture (filtres, curseur, missed),
                   # cleanup (préfixe de seq, history_pruned), reprise SQL, journalBell
journal_watch.go   # NOUVEAU : journalWatcher (inotify sur le dossier, regroupement, filet 1 s),
                   # journalFollower (curseur, pages de 500)
events_cli.go      # NOUVEAU : bsms events [--follow] et filtres
tui_events.go      # NOUVEAU : onglet 7 « journal » de la console
store.go           # migration 6 ; champ source + with() ; querier db/tx ; méthodes qui changent
                   # un état passées par st.change (enqueue, finish, expire, orphans, opt-out,
                   # cancel, priority, replay, purge, delete, messages) ; purge → cleanup
queue.go           # event (+ Seq, Source, Level, Ref, Events) ; pass.emit reçoit les événements
                   # consignés ; record pour started/stopped/phone_back/connect_failed
inbox.go,          # insertReceived, applyStop, pruneInbox, purgeReceived via st.change ;
inbox_fetch.go     # inbox_fetched/failed/unread_restored via st.record
events.go          # eventRing et seedEvents supprimés (statusTracker reste)
serve.go           # journalFollower → journal de serve ; st.with("serve"/"api"/"demo") ;
                   # nettoyage horaire
web.go             # fil lu dans la table (50 derniers), origine affichée
api.go, openapi.json  # GET /events ; /health events.last_seq
logs.go, live.go,  # libellés, niveaux, icônes lus dans eventKinds ; origine dans la ligne
queue_cli.go       # (eventLabels/eventLevels/eventSymbols remplacés)
tui.go, tui_view.go   # onglet 7, :events/:journal, aide ; st.with("console")
demo.go, demo_traffic.go  # reprise après remplissage ; trafic et reçus simulés en origine demo
cli.go             # commande events enregistrée ; withStore en origine cli
go.mod             # golang.org/x/sys direct
README.md          # section « Journal d'événements »
*_test.go          # journal_test, journal_watch_test, events_cli_test + store/serve/api/web/tui/demo
```

**Structure Decision**: projet Go à plat existant (package `main`). Le journal a ses propres
fichiers (`journal*.go`, `events_cli.go`, `tui_events.go`) ; il s'appuie sur la transaction
`inTx` existante, la connexion unique du `store`, le serveur API et le rafraîchissement de la
console.

## Complexity Tracking

Aucun écart à justifier.
