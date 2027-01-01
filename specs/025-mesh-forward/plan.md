# Implementation Plan: Transfert des SMS vers un réseau Meshtastic

**Branch**: `025-mesh-forward` | **Date**: 2027-01-01 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `specs/025-mesh-forward/spec.md`

## Summary

bsms parle directement à un nœud Meshtastic, en pur Go, par USB série ou TCP : trame
`0x94 0xC3` et quelques messages protobuf codés à la main avec `protowire` (R1, R2). Une session
à la demande lit les canaux puis envoie, sous un verrou partagé par `serve` et la CLI (R4).
« Remis au nœud » vient du `queueStatus` du paquet ; une coupure après écriture donne un
résultat inconnu, jamais renvoyé (R5).

Une file mesh durable (`mesh_message`) porte les envois de `bsms mesh send` et les SMS reçus
`mesh:<canal>`. Ces derniers sont routés dans la transaction de réception, avec les droits par
contact ou groupe (`mesh_right`, cascade) et le refus des expéditeurs inconnus (R7,
R8). La passe applique l'espacement (10 s), le débit (20/h), l'expiration (6 h) et les essais
chaque minute (R10).

Le reste :
- commandes `mesh send/on/off/status/allow/deny/rights` ;
- événements `mesh_*` et colonne `event.channel` ;
- API en lecture seule ;
- nœud simulé en démo.

Migration 8. Amendement 1.4.0 de la constitution (principe I).

## Technical Context

**Language/Version**: Go 1.27 (module `github.com/adriens/bsms`), `CGO_ENABLED=0`

**Primary Dependencies**: existantes ; promues d'indirectes à directes, sans nouveau module :
- `google.golang.org/protobuf` (`encoding/protowire` seulement, R1) ;
- `github.com/clipperhouse/uax29/v2` (graphèmes, R9).

`golang.org/x/sys/unix` (termios, R2) est déjà direct.

**Storage**: SQLite existante, migration 9 (la 8 est celle de la 026) :
- `mesh_message`, `mesh_channel`, `mesh_right` ;
- `event.channel` ;
- réglages `mesh.*` dans `setting` (data-model.md).

**Testing**: `go test` avec :
- un faux nœud sur 127.0.0.1:0, avec ses modes de panne (R15) ;
- le faux téléphone pour la réception ;
- des bases temporaires.

Aucun nœud réel, aucun SMS réel.

**Target Platform**: Linux (amd64, arm64, armv7), y compris le Cardputer Zero (TCP local).

**Project Type**: CLI Go, un seul paquet `main` à la racine.

**Performance Goals**:
- SC-001 : moins de 10 s de la commande à l'appli, soit une session : config ≤ 10 s, en pratique < 1 s en local.
- SC-002 : moins de 2 min du SMS au canal (intervalle de relève + passe mesh d'au plus 1 s).

**Constraints**:
- payload ≤ 233 octets ;
- un seul client TCP par nœud, un seul ouvreur série ;
- jamais de clé de canal ;
- journal sans nom, numéro ni texte (II) ;
- résultat inconnu jamais renvoyé (III) ;
- désactivé par défaut ;
- démo sans émission.

**Scale/Scope**: un nœud, 8 canaux au plus, quelques dizaines de messages par jour. Fichiers
`mesh_*.go` isolés, plus des points d'accroche dans :
- `store.go` ;
- `inbox.go` ;
- `inbox_fetch_cli.go` ;
- `serve.go` ;
- `journal.go` ;
- `events_cli.go` ;
- `api.go` ;
- `contacts.go` (réglages) ;
- `cli.go` ;
- `demo*.go` ;
- `README.md`.

## Constitution Check

| Principe | Vérification | État |
|---|---|---|
| I. Local et Bluetooth uniquement | connexion **sortante** vers un nœud Meshtastic (USB série ou TCP) : non prévue par 1.3.0 → amendement 1.4.0 (R16) ; jamais d'écoute, désactivé sans `mesh.node`, API mesh en lecture seule sur le port existant | ⚠ justifié (Complexity Tracking) |
| II. Données personnelles | texte et nom du contact seulement dans `mesh_message` (local, rétention de l'historique) ; événements `mesh_*` sans nom, numéro ni texte ; API sans texte ; masquage respecté ; numéros fictifs dans les tests | ✓ |
| III. Envoi sûr | droits explicites, public jamais implicite, expéditeur inconnu refusé (un numéro = un contact depuis 026) ; `unknown` jamais renvoyé ; `res`≠0 renvoyé seulement parce que rien n'a été accepté (R5) ; `--dry-run` | ✓ |
| IV. Tests sans effet réel | faux nœud, nœud simulé en démo, aucune ouverture série réelle dans les tests | ✓ |
| V. CLI simple et stable | codes 0/1/2/3/4 (FR-014 alignée) ; `--json` partout ; aide et messages en français ; commandes existantes inchangées | ✓ |
| VI. Envoi dès que possible | `mesh send` et `inbox fetch` sans `serve` font une passe immédiate ; `serve` draine la file | ✓ |
| Dépendances minimales | aucun nouveau module ; deux modules indirects promus, justifiés (R1, R9) | ✓ |
| Qualité | cycle Spec Kit, gofmt/vet/test, README et aide dans le même changement | ✓ |

Réévaluation après conception (Phase 1) : aucun autre écart. L'API reste sur le port et
l'authentification existants. Le nœud n'est jamais contacté par l'API.

## Project Structure

### Documentation (this feature)

```text
specs/025-mesh-forward/
├── spec.md
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/cli.md
├── contracts/api.md
├── checklists/requirements.md
└── tasks.md            # /speckit-tasks
```

### Source Code (repository root)

```text
mesh_proto.go     # encodage/décodage protowire ToRadio/FromRadio/MeshPacket/Data/Channel/QueueStatus (R1)
mesh_link.go      # trame 0x94 0xC3, ouverture TCP, session want_config → canaux, envoi + queueStatus (R2, R4, R5)
mesh_serial.go    # port série : termios brut 115200, réveil, erreurs traduites (R2, R3)
mesh_store.go     # migration 9, file mesh, canaux, droits effectifs, réglages mesh.* (data-model.md)
mesh_route.go     # préfixe mesh:, décision de routage dans la transaction de réception (R7, R8)
mesh_chunk.go     # découpage 233 octets en graphèmes, k/n, troncature (R9)
mesh_pass.go      # passe : expiration, débit, espacement, verrou <base>.mesh.lock, meshLoop de serve (R10)
mesh_cli.go       # bsms mesh send/on/off/status/allow/deny/rights (contracts/cli.md)
mesh_api.go       # GET /mesh, /mesh/channels, /mesh/rights, /mesh/messages (contracts/api.md)
mesh_sim.go       # nœud simulé (démo) et faux nœud des tests (R15)
mesh_*_test.go    # protocole, lien, découpage, routage, passe, CLI, API
store.go          # ajout de la migration 9 à la liste
inbox.go          # appel de meshRoute dans insertReceived
inbox_fetch_cli.go# passe mesh après relève sans serve (R11)
serve.go          # goroutine meshLoop
journal.go        # famille mesh_* (R13)
events_cli.go     # --name avec * final ; api.go : même filtre, routes mesh
contacts.go       # knownSettings mesh.* ; états mesh.enabled/since/until refusés par config set
cli.go            # sous-commande mesh, codes de sortie dans l'aide
demo*.go          # nœud simulé, SMS mesh: dans le trafic de démo
README.md         # section « Transfert Meshtastic » (liens, sécurité TCP, groupe dialout, droits)
.specify/memory/constitution.md  # 1.4.0, commit dédié (R16)
```

**Structure Decision**: tout le mesh dans des fichiers `mesh_*.go` du paquet `main`, avec des
points d'accroche minimaux dans l'existant. Les tests ne dépendent que du faux nœud.

## Complexity Tracking

| Écart | Pourquoi c'est nécessaire | Alternative plus simple écartée parce que |
|---|---|---|
| Principe I : connexion sortante vers un nœud Meshtastic | c'est l'objet de la feature (issue #82) ; le nœud est un périphérique local (USB) ou un service local (TCP) | passer par la CLI Python `meshtastic` : programme externe, dépendance système (FR-001, SC-005) ; MQTT : réseau en plus, broker à exposer |
