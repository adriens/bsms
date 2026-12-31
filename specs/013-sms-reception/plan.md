# Implementation Plan: Réception des SMS (relève de la boîte de réception du téléphone)

**Branch**: `013-sms-reception` | **Date**: 2027-01-01 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `specs/013-sms-reception/spec.md`

## Summary

`bsms` relève par MAP la boîte de réception du téléphone (`telecom/msg/inbox`) : listing obexd
`ListMessages` borné par date (métadonnées seules, n'altère jamais l'état lu — vérifié sur S23),
puis `Message1.Get` sur les seuls messages jamais vus pour obtenir le texte exact (le « sujet » du
listing est tronqué ou vide dans 1 cas sur 3 — vérifié). Après chaque `Get` d'un message non lu,
l'état lu est relu et, au besoin, remis à non lu (parade pour les téléphones qui le changeraient ;
le S23 ne le change pas). Les SMS sont enregistrés dans une nouvelle table `inbox` (migration 5),
dédupliqués par poignée MAP et par empreinte (expéditeur, date, texte) contre la renumérotation.
La relève tourne dans la boucle de `serve` entre deux passes d'envoi, sous le même verrou de
transfert, seulement quand la file est vide et que l'intervalle `inbox.interval` (60 s) est
écoulé ; elle s'interrompt entre deux messages dès qu'un SMS est mis en file. Nouvelles
commandes `bsms inbox fetch|list|show|stop|purge`, API `GET /inbox` et `GET /inbox/{id}`, onglet
console « Reçus » (touche 6), carte web « SMS reçus 24 h », SMS reçus fictifs dans `bsms demo`.
Réception désactivée par défaut (`inbox.enabled`), point de départ mémorisé à l'activation.
Aucune nouvelle dépendance.

## Technical Context

**Language/Version**: Go 1.27 (module `github.com/adriens/bsms`)

**Primary Dependencies**: existantes (godbus/dbus v5, cobra, fang, lipgloss v2, bubbletea v2,
`html/template`, modernc SQLite) ; aucune nouvelle (analyse du bMessage et des mots-clés STOP
écrite à la main, `golang.org/x/text` non requis : R8)

**Storage**: SQLite locale existante ; migration 5 : tables `inbox` et `inbox_seen` (R4, R5) ;
réglages `inbox.enabled`, `inbox.interval`, `inbox.retention` et interne `inbox.since`

**Testing**: `go test` : téléphone simulé (`fakePhone`) étendu à la boîte de réception, qui
enregistre toute modification (SC-005) ; tests de la relève, de la déduplication (100 relèves,
SC-002), de la renumérotation, du rapprochement du carnet, de la conservation, des mots-clés STOP,
de la priorité des envois (SC-003), des journaux sans numéro ni texte (SC-004) ; `httptest` pour
l'API et la carte web ; aucun Bluetooth

**Target Platform**: Linux (BlueZ 5.x, obexd), Android avec MAP (vérifié : Galaxy S23, Android 17)

**Project Type**: CLI mono-binaire avec démon (`serve`), console (`console`) et démo (`demo`)

**Performance Goals**: SMS consultable < 2 min après réception avec `serve` (SC-001 : intervalle
60 s + relève) ; une relève sans nouveau SMS = 1 listing (< 2 s) ; relève bornée à 200 nouveaux
messages et 60 s (R6), reprise à la suivante

**Constraints**: `CGO_ENABLED=0` ; aucune modification de la boîte du téléphone (FR-002) ; la
relève ne passe jamais avant un envoi (FR-006) ; journaux sans numéro ni texte (FR-017) ;
messages en français ; base 0700/0600 (FR-018)

**Scale/Scope**: ~1 300 lignes de Go + tests ; README ; contrat OpenAPI

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principe | Vérification | État |
|----------|--------------|------|
| I. Local et Bluetooth | relève par MAP/BlueZ uniquement ; API existante sur la boucle locale avec la même authentification ; aucun nouveau port | ✅ |
| II. Données protégées | SMS reçus dans la base 0600 ; conservation 30 j par défaut, purge explicite ; journaux sans numéro ni texte (FR-017, testé) ; web sans expéditeur ni texte ; tests et démo fictifs (+6870000xx) | ✅ |
| III. Envoi sûr (NN) | aucun envoi ajouté, pas de réponse automatique ; la relève ne coupe aucun transfert (même verrou) et cède la place aux envois ; `inbox stop` ne fait qu'enregistrer un refus, ce qui rend l'envoi plus prudent | ✅ |
| IV. Tests sans effet réel (NN) | `fakePhone` + bases temporaires ; vérification réelle manuelle seulement, avec accord (quickstart) | ✅ |
| V. CLI simple et stable | nouveau groupe `inbox` ; codes 0/1/2 inchangés ; JSON stable ; aucune dépendance | ✅ |
| VI. Envoi dès que possible | relève seulement file vide, interrompue dès qu'un SMS est mis en file (R6) | ✅ |
| Contraintes | migration versionnée (5) sans perte | ✅ |
| Qualité | README et OpenAPI dans le même changement | ✅ |

Re-vérification post-design : ✅ inchangé ([data-model.md](./data-model.md),
[contracts/](./contracts/)).

## Project Structure

### Documentation (this feature)

```text
specs/013-sms-reception/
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
phone.go           # session : + Inbox(ctx, from, offset, max) et Message(ctx, handle)
obex.go            # mapSession : ListMessages (inbox, PeriodBegin, Fields), Message1.Get,
                   # relecture et remise à non lu (R2) ; erreurs d'accès en français (FR-019)
bmessage.go        # parseBMessage : texte entre BEGIN:MSG/END:MSG (UTF-8, plusieurs BBODY)
inbox.go           # NOUVEAU : modèle, migration 5, store (insert dédupliqué, list, get,
                   # markRead, stop, purge, conservation), mots-clés STOP, rapprochement du carnet
inbox_fetch.go     # NOUVEAU : relève (fetcher) partagée par inbox fetch, serve et demo
inbox_cli.go       # NOUVEAU : bsms inbox fetch|list|show|stop|purge
store.go           # migration 5 ; purge à l'ouverture inclut la conservation inbox
contacts.go        # knownSettings : inbox.enabled/interval/retention ; inbox.since posé
                   # à l'activation
queue.go           # watch : relève après une passe, file vide, intervalle écoulé (R6)
serve.go, demo.go  # relève branchée dans serve et demo ; événements journal sans contenu
demo_phone.go,     # simPhone : boîte de réception fictive qui se remplit (US5)
demo_traffic.go
api.go, openapi.json  # GET /inbox, GET /inbox/{id} ; OpenAPI
web.go, metrics.go # carte « SMS reçus 24 h » + écart
tui.go, tui_view.go,  # onglet « Reçus » (6), compteur de non-lus, détail marque lu
tui_inbox.go       # NOUVEAU : lignes et détail des SMS reçus
mask.go            # inbox list/show masqués (014)
README.md          # section « Réception des SMS »
*_test.go          # inbox_test, inbox_cli_test, + api/web/tui/serve/demo
```

**Structure Decision**: projet Go à plat existant (package `main`). La réception a ses propres
fichiers (`inbox*.go`, `tui_inbox.go`) ; elle réutilise le verrou de transfert, la boucle `watch`,
la normalisation des numéros et le serveur API existants.

## Complexity Tracking

Aucun écart à justifier.
