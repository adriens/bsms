# Implementation Plan: Répondre par SMS depuis le réseau Meshtastic

**Branch**: `027-mesh-reply` | **Date**: 2027-01-02 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `specs/027-mesh-reply/spec.md`

## Summary

**La connexion**
- Pendant `bsms serve`, avec le transfert actif et au moins un nœud de confiance, bsms garde une
  **connexion permanente** au nœud de la maison, sous le verrou mesh de la 025 (R4).
- La file mesh passe par cette connexion, avec un heartbeat toutes les 5 min et une reconnexion
  chaque minute.
- La CLI continue de suivre `serve` quand le verrou est pris.

**L'authentification** (R2)
- Un paquet reçu n'est accepté que s'il remplit toutes ces conditions : message direct adressé
  au nœud de bsms, chiffré par clé publique (`pki_encrypted`), venant d'un nœud de confiance, et
  portant exactement la clé retenue par `bsms mesh trust`.
- Ces indications sont fournies par le firmware et vérifiées sur le banc (2.7.26).
- Le firmware rejette déjà lui-même les messages directs chiffrés par canal, et garde la première
  clé vue pour chaque nœud.

**Le chemin d'une réponse**
- Reconnaissance : le `reply_id` de la réponse désigne un morceau transféré en direct à ce nœud
  depuis moins de 24 h (R5).
- Destinataire : l'expéditeur du SMS d'origine, résolu **maintenant**. Il doit avoir le droit
  `direct` et ne pas être désinscrit.
- Envoi : le SMS entre dans la file SMS existante (`sms.mesh_rx_id`) et part dès que possible
  (R6).
- Doublons : écartés par `UNIQUE (node, packet_id)` (R7).
- Limites : plafonds de 10/h et 20/24 h, calculés sur la file SMS. Au-delà du plafond du jour,
  les réponses se coupent seules. Le SMS `mesh:stop` d'un contact autorisé les coupe aussi
  (R8).

**Les accusés** (R9)
- Ce sont des lignes `origin = 'ack'` de la file mesh, prioritaires et hors débit.
- Réactions ⏳ ✅ ❌, et un texte seulement en cas de refus ou d'échec.
- L'accusé radio est natif du firmware.

**Le reste**
- `mesh:` et `mesh:direct` : transfert en message direct chiffré à chaque nœud de confiance
  (R12).
- Nouvelles commandes `mesh trust` et `mesh untrust` ; ajout de `mesh on --replies`.
- API en lecture seule ; nœud de confiance simulé en démo.
- Migration 10. Amendement 1.5.0 de la constitution (principe I, R13).

## Technical Context

**Language/Version**: Go 1.27 (module `github.com/adriens/bsms`), `CGO_ENABLED=0`

**Primary Dependencies**: aucune nouvelle. `protowire` (déjà direct depuis la 025) pour les
champs ajoutés (R1).

**Storage**: SQLite existante, migration 10 (data-model.md) :
- `mesh_message` reconstruite (`ack`, `dest`, `reply_to`, `emoji`) ;
- nouvelles tables `mesh_node`, `mesh_trust`, `mesh_rx` ;
- nouvelles colonnes `sms.mesh_rx_id` et `event.node` ;
- réglages `mesh.reply_*` et `mesh.replies*`.

**Testing**: `go test -p 1`, avec :
- le faux nœud étendu (R14) : NodeDB, paquets injectés, paquets émis enregistrés, second client
  qui ferme le premier ;
- le faux téléphone ;
- des bases temporaires.

Aucun nœud réel, aucun SMS réel. Le bout en bout réel est un auto-test manuel de l'utilisateur
(quickstart §5).

**Target Platform**: Linux (amd64, arm64, armv7).

**Project Type**: CLI Go, un seul paquet `main` à la racine.

**Performance Goals**: SC-001, moins de 15 s de la réponse dans l'appli au SMS en file. La
connexion est permanente, donc le délai se réduit au trajet radio plus le traitement (< 1 s) ;
la réaction ⏳ passe en tête de la file mesh, avec l'espacement de 10 s au pire.

**Constraints**:
- un seul client TCP par nœud : verrou tenu par `serve` ;
- jamais de clé privée ni de clé de canal ; seulement les clés **publiques** des nœuds de
  confiance ;
- journal sans contact, numéro ni texte ;
- résultat inconnu jamais relancé ;
- réponses désactivées par défaut, et rallumées **seulement** par la CLI locale ;
- démo sans émission.

**Scale/Scope**: un nœud de maison, quelques nœuds de confiance, au plus 20 SMS nés du mesh par
jour.

## Constitution Check

| Principe | Vérification | État |
|---|---|---|
| I. Local et Bluetooth uniquement | connexion sortante **permanente** pendant `serve`, vers le seul nœud de `mesh.node`, quand des nœuds de confiance existent. La 1.4.0 dit « le temps d'un échange » → amendement **1.5.0** (R13). Toujours aucune écoute, aucune clé de canal, et aucune connexion aux nœuds de confiance | ⚠ justifié (Complexity Tracking) |
| II. Données personnelles | aucun texte dans `mesh_rx`, les événements ou l'API ; les événements n'ont pas de contact (`sms_id`, `inbox_id` et `node` seulement, qui est l'appareil de l'utilisateur). Le contact de `mesh:stop` n'est affiché que par `mesh status`, un résultat demandé. **Écart corrigé dans la spec** : FR-011b et FR-015 disaient « avec le contact » | ✓ |
| III. Envoi sûr | destinataire résolu au moment de la réponse (contact unique, droit `direct`, pas désinscrit) ; sinon refus. Numéro retenu affiché par `mesh status`, `queue list` et l'API ; ✅ = accepté par le téléphone ; `unknown` jamais relancé (❌ avec texte) ; doublons impossibles (`UNIQUE`) | ✓ |
| IV. Tests sans effet réel | faux nœud avec paquets chiffrés simulés, faux téléphone, démo simulée ; le seul SMS réel est l'auto-test manuel de l'utilisateur vers lui-même | ✓ |
| V. CLI simple et stable | `trust`, `untrust`, `on --replies` ; codes de la 025 ; `--json` ; commandes existantes inchangées (`mesh on` sans option garde son sens) | ✓ |
| VI. Envoi dès que possible | SMS nés du mesh dans la file SMS, drainée aussitôt par `serve` | ✓ |
| Dépendances minimales | aucun module ajouté | ✓ |
| Qualité | cycle Spec Kit, gofmt, vet et tests ; README, aide et `docs/mesh-banc.md` dans le même changement | ✓ |

Réévaluation après conception (Phase 1) : aucun autre écart. L'API reste en lecture seule, sur le
port et avec l'authentification existants. Activer les réponses ou déclarer un nœud de confiance
n'est possible qu'en CLI.

## Project Structure

### Documentation (this feature)

```text
specs/027-mesh-reply/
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
mesh_proto.go     # + from, want_ack, rx_time, via_mqtt, public_key, pki_encrypted, reply_id, emoji, request_id,
                  #   node_info (User.public_key), heartbeat, ROUTING_APP (R1)
mesh_link.go      # session permanente : lecteur qui répartit paquets / node_info / queueStatus ; envoi DM ; heartbeat (R3, R4)
mesh_store.go     # migration 10 (reconstruction de mesh_message, mesh_node, mesh_trust, mesh_rx, sms.mesh_rx_id, event.node),
                  # réglages mesh.reply_* / mesh.replies*, purge max(retention, fenêtre)
mesh_trust.go     # nouveau : copie des nœuds, trust/untrust, empreintes, détection de clé changée (R11)
mesh_reply.go     # nouveau : meshReceive : authentification, doublons, reconnaissance, contact, plafonds,
                  # mise en file SMS, accusés ⏳ ✅ ❌ et textes, coupures (R2, R5–R9)
mesh_route.go     # mesh: / mesh:direct (transfert direct par nœud de confiance), mesh:stop, noms réservés (R12)
mesh_pass.go      # priorité des accusés, débit hors ack, meshLink (connexion permanente) / meshLoop, meshDisable → réponses (R4)
mesh_cli.go       # trust, untrust, on --replies, status (réponses, confiance, sms mesh, lien) (contracts/cli.md)
mesh_api.go       # /mesh (replies, link, trusted), /mesh/trusted, /mesh/replies, champs de /mesh/messages (contracts/api.md)
mesh_sim.go       # NodeDB, inject(), paquets émis, KickOnConnect, nœud de confiance de démo qui répond (R14)
mesh_*_test.go    # authentification, fenêtre, droits, doublons, plafonds, mesh:stop, accusés, connexion permanente
store.go          # migration 10 dans la liste
queue.go          # fin d'un SMS né du mesh → accusé ✅/❌ (par la passe de meshLink, R9)
api.go            # mesh_rx_id dans /messages ; routes
journal.go        # nouveaux événements mesh_* et colonne node (data-model.md)
contacts.go       # knownSettings mesh.reply_* ; états mesh.replies* refusés par config set
serve.go          # meshLink à la place de meshLoop selon la condition de R4
demo*.go          # nœud de confiance simulé, @equipe autorisé au direct, SMS « mesh: » dans le trafic
README.md         # section « Répondre depuis Meshtastic » (sécurité, trust, réponses, mesh:stop, plafonds)
docs/mesh-banc.md # config Lora: Module: sim au lieu de -s, ignore_mqtt seul, NodeInfo, piège « legacy DM »
.specify/memory/constitution.md  # 1.5.0, commit dédié (R13)
```

**Structure Decision**: comme en 025, tout le mesh reste dans des fichiers `mesh_*.go`. La
réception a son fichier (`mesh_reply.go`), et la confiance aussi (`mesh_trust.go`). Les points
d'accroche dans l'existant restent minimaux.

## Complexity Tracking

| Écart | Pourquoi c'est nécessaire | Alternative plus simple écartée parce que |
|---|---|---|
| Principe I : connexion sortante permanente au nœud pendant `serve` | recevoir les messages directs dès leur arrivée. `meshtasticd` n'accepte qu'un client, et ne garde pour lui qu'une petite file | sessions courtes répétées : messages perdus entre deux sessions, config relue à chaque fois ; MQTT : un réseau en plus, et il faudrait lire les clés (interdit) |
| Reconstruction de `mesh_message` | SQLite ne peut pas modifier le `CHECK` de `origin` | une table d'accusés à part dupliquerait la passe, l'espacement, le résultat inconnu et le journal de la 025 |
