# Tasks: Répondre par SMS depuis le réseau Meshtastic

**Input**: Design documents from `specs/027-mesh-reply/`
**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/cli.md, contracts/api.md, quickstart.md

**Tests**: demandés par la spec (FR-018) et la constitution (IV) : tests Go avec le faux nœud
étendu (paquets injectés, NodeDB, paquets émis enregistrés) et le faux téléphone, écrits avant le
code de chaque partie. Numéros fictifs `+6870000xx`, nœuds fictifs `!0000000b`, `!00de0001`.
Aucun nœud réel, aucun SMS réel.

**Déjà fait** : constitution 1.5.0 (research.md R13), commit `ef37c9a`.

## Format: `[ID] [P?] [Story] Description`

## Phase 1: Setup

- [X] T001 Vérifier qu'aucun module n'est ajouté : `go.mod` et `go.sum` inchangés à la fin (`protowire` déjà direct depuis la 025) (plan.md, Technical Context)

## Phase 2: Foundational (bloque toutes les histoires)

- [X] T002 [P] Étendre `mesh_proto_test.go` : aller-retour `MeshPacket` avec `from`, `want_ack`, `rx_time`, `via_mqtt`, `public_key` (32 octets), `pki_encrypted` ; `Data` avec `request_id`, `reply_id`, `emoji` ; `ToRadio.heartbeat` ; décodage `FromRadio.packet` et `FromRadio.node_info` (`NodeInfo.num`, `User.long_name`, `User.short_name`, `User.public_key`) ; `ROUTING_APP` reconnu avec `error_reason` ; champs inconnus sautés (research.md R1)
- [X] T003 Implémenter les champs de T002 dans `mesh_proto.go` (toujours `protowire`) ; T002 vert
- [X] T004 Écrire `mesh_store_test.go` (cas migration 10) puis la migration 10 dans `store.go` et `mesh_store.go`, dans une transaction :
  - reconstruction de `mesh_message` (copie, suppression, renommage, index recréés) avec data-model.md `Message mesh.origin` (`ack`), `Message mesh.channel` (`direct`), `Message mesh.dest`, `Message mesh.reply_to`, `Message mesh.emoji`, les deux `CHECK` et les index `mesh_message_reply` et `mesh_message_ack` ;
  - tables `mesh_node` (data-model.md `Nœud connu.num`, `Nœud connu.long_name`, `Nœud connu.short_name`, `Nœud connu.public_key`, `Nœud connu.seen_at`), `mesh_trust` (`Nœud de confiance.num`, `Nœud de confiance.name`, `Nœud de confiance.public_key`, `Nœud de confiance.created_at`), `mesh_rx` (`Message direct reçu.node`, `.packet_id`, `.pki`, `.reply_id`, `.received_at`, `.result`, `.cause`, `.batch`, `.sms_id`, `.ack`, `UNIQUE (node, packet_id)`) ;
  - colonnes `sms.mesh_rx_id` (data-model.md `SMS né du mesh.mesh_rx_id`, index `sms_mesh`) et `event.node` (data-model.md `Événements.node`).

  Tests : migration sur une base 9 avec des lignes de la 025 conservées (`dest` NULL) ; contraintes refusées (`direct` sans `dest`, `ack` sans `reply_to`, clé de 31 octets, `result` inconnu, doublon `(node, packet_id)`) ; `sms_id` à NULL après suppression du SMS
- [X] T005 [P] Ajouter à `knownSettings` (`contacts.go`) `mesh.reply_window`, `mesh.reply_rate`, `mesh.reply_daily` avec les validations de data-model.md (`Réglages et état.mesh.reply_window`, `.mesh.reply_rate`, `.mesh.reply_daily`) ; `config set` refuse `mesh.replies`, `mesh.replies_cause`, `mesh.replies_by`, `mesh.replies_at` (code 2, « utilise bsms mesh on --replies ») ; tests dans `contacts_cli_test.go`
- [X] T006 [P] Nouveaux événements dans `journal.go` (`mesh_rx_queued`, `mesh_rx_refused`, `mesh_rx_rejected`, `mesh_rx_duplicate`, `mesh_ack_sent`, `mesh_replies_on`, `mesh_replies_off`, `mesh_stop_refused`, `mesh_trusted`, `mesh_untrusted`, avec leurs niveaux selon data-model.md « Événements ») ; champ `Node` dans `event` (`queue.go`) lu et écrit avec la colonne, affiché par `bsms events` et `/events` ; tests dans `events_cli_test.go` et `api_test.go`, y compris l'absence de nom, de numéro et de texte (SC-006)
- [X] T007 Étendre le faux nœud `mesh_sim.go` (research.md R14) :
  - NodeDB configurable (numéro, noms, clé) envoyée en `node_info` à la session ;
  - `inject(packet)` : paquet reçu poussé au client (DM chiffré ou non, clé fausse, canal, doublon, réaction) ;
  - paquets émis enregistrés avec `to`, `pki_encrypted`, `public_key`, `reply_id`, `emoji` ;
  - modes `PKI_FAILED` et `PKI_SEND_FAIL_PUBLIC_KEY` (`res` ≠ 0) ;
  - `KickOnConnect` : un second client ferme le premier ;
  - heartbeats comptés
- [X] T008 Écrire `mesh_trust_test.go` puis `mesh_trust.go` (research.md R11) :
  - copie `mesh_node` remplacée à chaque session et mise à jour par une `node_info` (le nœud de bsms exclu) ;
  - `meshTrust(num)` : nœud inconnu, sans clé, nœud de bsms → erreurs d'usage ; déjà déclaré avec la même clé → rien ; autre clé → remplacement signalé (ancienne et nouvelle empreinte) ;
  - `meshUntrust(num)` : absent → sans effet ; morceaux en attente vers ce nœud annulés ;
  - `keyChanged` = `mesh_node.public_key` ≠ `mesh_trust.public_key` ;
  - empreinte base64 de 44 caractères et préfixe de 8
- [X] T009 Écrire `mesh_link_test.go` (cas connexion permanente) puis la session longue dans `mesh_link.go` (research.md R3, R4) :
  - lecteur qui répartit `packet` / `node_info` / `queueStatus` ;
  - envoi d'un message direct (`to`, `want_ack`, `pki_encrypted`, `public_key` retenue) et d'une réaction (`reply_id`, `emoji` = 1) ;
  - `res` ≠ 0 ou `ROUTING_APP` avec `error_reason` → `refused` avec la cause « clé du nœud refusée », sans renvoi ;
  - `heartbeat` après 5 min sans trafic (raccourci en test) ;
  - `disconnect` propre à la fermeture
- [X] T010 Écrire `mesh_pass_test.go` (cas 027) puis adapter `mesh_pass.go` :
  - ordre `(origin = 'ack') DESC, id` ;
  - `mesh.rate` ne compte que `origin IN ('send', 'sms')` ;
  - l'espacement s'applique aux accusés ;
  - résolution d'un morceau `direct` vers son nœud (plus de nœud de confiance → `cancelled`) ;
  - purge : morceaux directs `sent` gardés `max(retention, mesh.reply_window)` (data-model.md `Message mesh.dest`, « Rétention ») ;
  - purge des lignes `mesh_rx` avec la rétention de l'historique (data-model.md `Message direct reçu.received_at`, « Effacement »), `sms.mesh_rx_id` passé à NULL
- [X] T011 Écrire le test puis `meshLink` (goroutine de connexion permanente, `mesh_pass.go`, research.md R4) :
  - démarre quand `serve` tourne, le transfert est actif et au moins un nœud de confiance existe ; sinon `meshLoop` de la 025 ;
  - tient `<base>.mesh.lock` toute la session ; la CLI (`mesh send`) suit alors `serve` ;
  - passe de la file chaque seconde sur la même session ;
  - coupure → `mesh_node_lost`, nouvel essai chaque minute, `mesh_node_back` ;
  - condition perdue (`mesh off`, `untrust` du dernier) → `disconnect` et retour à `meshLoop` ;
  - branchement dans `serve.go` ; test dans `serve_test.go` avec le faux nœud

**Checkpoint**: protocole, tables, connexion permanente et confiance testés avec le faux nœud.

## Phase 3: User Story 1 - Recevoir un SMS en direct et y répondre (P1) 🎯 MVP

**Goal**: `mesh:` transféré en direct aux nœuds de confiance, réponse authentifiée → SMS au bon contact, accusés ⏳ ✅ ❌ (research.md R2, R5, R6, R7, R9, R12).

**Independent Test**: base avec `!0000000b` de confiance, réponses actives (réglages écrits par le test), `maman` autorisée au direct. SMS fictif `mesh: Tu es bien arrivé ?` → le faux nœud reçoit un message direct chiffré `Maman : Tu es bien arrivé ?`. Une réponse injectée (`reply_id` = ce paquet) → SMS en file vers `+687000001`, réaction ⏳ émise, puis ✅ quand le faux téléphone accepte.

- [X] T012 [US1] Écrire dans `mesh_route_test.go` les cas directs (research.md R12, data-model.md « Préfixe d'un SMS reçu ») :
  - `mesh: texte` et `mesh:direct texte` → un lot par nœud de confiance (`Message mesh.channel` = `direct`, `Message mesh.dest`), morceaux `k/n`, `Nom : texte` ;
  - sans droit `direct`, aucun nœud de confiance, transfert inactif → avertissement, rien en file ;
  - droit `direct` hérité d'un groupe ;
  - `mesh:famille` inchangé (025) ;
  - transfert direct actif même réponses désactivées
- [X] T013 [US1] Implémenter le transfert direct dans `mesh_route.go` ; `mesh allow|deny … direct` accepté dans `mesh_cli.go` (canal réservé) ; T012 vert
- [X] T014 [US1] Écrire `mesh_reply_test.go` (authentification, research.md R2) :
  - canal, `to` ≠ nœud de bsms, `from` = nœud de bsms → ignoré sans événement ni accusé ;
  - `pki_encrypted` faux, clé absente ou ≠ 32 octets, nœud non déclaré, clé ≠ clé retenue → `mesh_rx_rejected` avec la cause, aucun accusé, aucune ligne `mesh_rx` (SC-002)
- [X] T015 [US1] Écrire dans `mesh_reply_test.go` les cas de reconnaissance et de destinataire (research.md R5, data-model.md « Reconnaître une réponse ») :
  - réponse à un morceau `1/1` puis `2/3` → même contact (US1.2) ;
  - `reply_id` absent, inconnu, d'un autre nœud, ou plus vieux que `mesh.reply_window` → refus avec texte d'usage ;
  - contact supprimé, numéro changé, droit `direct` retiré, contact désinscrit → refus, jamais d'envoi ;
  - texte vide ou blanc → refus ; texte commençant par `mesh:` envoyé tel quel ;
  - réponses désactivées → refus « réponses désactivées » ;
  - chaque refus d'un nœud de confiance écrit une ligne `mesh_rx` (data-model.md `Message direct reçu.result` = `refused`, `Message direct reçu.cause` sans donnée personnelle), aucun SMS, `mesh_rx_refused`
- [X] T016 [US1] Écrire dans `mesh_reply_test.go` les cas de mise en file et de doublon (research.md R6, R7) :
  - SMS en file (data-model.md `SMS né du mesh.mesh_rx_id`), queue `default`, échéance 24 h, segments ≤ 3, texte sans nom ajouté (FR-007) ;
  - `mesh_rx` écrit (data-model.md `Message direct reçu.result` = `queued`, `.batch`, `.sms_id`) ;
  - ⏳ en file dans la même transaction (`Message direct reçu.ack` = `waiting`) ;
  - même `(node, packet_id)` deux fois, et après réouverture de la base → un seul SMS, `mesh_rx_duplicate`, aucun nouvel accusé (SC-004)
- [X] T017 [US1] Implémenter `meshReceive` dans `mesh_reply.go` (authentification, doublon, reconnaissance, contact, mise en file, ⏳, textes de refus `bsms : <cause>` ≤ 233 octets, événements sans contact) et l'appeler depuis le lecteur de `meshLink` ; T014 à T016 verts
- [X] T018 [US1] Écrire le test puis les accusés finaux dans `mesh_reply.go` / `mesh_pass.go` (research.md R9) : SMS `sent` → ✅ ; `rejected`, `unknown`, `expired`, `cancelled` → ❌ et texte de cause ; états intermédiaires → rien ; `Message direct reçu.ack` passe à `done` une seule fois ; `mesh_ack_sent` avec `state` ; aucun texte en cas de succès (SC-007)
- [X] T019 [US1] Test de bout en bout dans `serve_test.go` avec le faux téléphone et le faux nœud : SMS `mesh:` reçu → DM émis → réponse injectée → SMS envoyé → ⏳ puis ✅ émis, en moins de 15 s (SC-001) ; aucun texte dans `event` (SC-006)

**Checkpoint**: MVP, aller et retour complet avec le faux nœud et le faux téléphone.

## Phase 4: User Story 2 - Déclarer ses nœuds de confiance et activer les réponses (P2)

**Goal**: `mesh trust/untrust`, `mesh on --replies`, plafonds, `mesh:stop`, `status`, API en lecture seule, démo (contracts/cli.md, contracts/api.md, research.md R8, R10, R11, R14).

**Independent Test**: sans nœud de confiance, une réponse injectée de `!0000000b` → `mesh_rx_rejected` (nœud non autorisé), aucun SMS. Après `bsms mesh trust !0000000b` et `bsms mesh on --replies` → un SMS. `bsms mesh status` montre la confiance, l'état des réponses et les compteurs.

- [X] T020 [US2] Écrire `TestMeshTrust` dans `mesh_cli_test.go` puis `bsms mesh trust|untrust` dans `mesh_cli.go` (enregistrés dans `cli.go`) : formats `!abcd1234`, `abcd1234`, décimal ; nom refusé ; session si le verrou est libre, sinon copie `mesh_node` ; sorties texte et `--json` ; codes de contracts/cli.md ; `mesh_trusted` / `mesh_untrusted` ; clé changée affichée
- [X] T021 [US2] Écrire `TestMeshReplies` puis `mesh on [--replies]` et `mesh off` dans `mesh_cli.go` et `meshDisable` (`mesh_pass.go`), selon data-model.md « Transitions de `mesh.replies` » (`Réglages et état.mesh.replies`, `.mesh.replies_cause`, `.mesh.replies_at`) : trois avertissements de `--replies` ; `on` sans `--replies` désactive ; `off` et échéance coupent aussi les réponses et annulent les accusés en attente ; `mesh_replies_on`
- [X] T022 [US2] Écrire les tests puis les plafonds dans `mesh_reply.go` (research.md R8, data-model.md « Plafonds ») : 11ᵉ de l'heure refusée (warn au premier, info ensuite) ; 21ᵉ sur 24 h refusée et coupure (`Réglages et état.mesh.replies_cause` = `daily`, `mesh_replies_off` erreur) ; réponses suivantes → « réponses coupées (plafond du jour) » ; rallumage seulement par `mesh on --replies` (SC-005)
- [X] T023 [US2] Écrire les tests puis `mesh:stop` dans `mesh_route.go` (research.md R8, R12) : casse et espaces ignorés ; contact avec droit `direct` (direct ou hérité) → coupure (`Réglages et état.mesh.replies_cause` = `stop`, `Réglages et état.mesh.replies_by`, `mesh_replies_off` avec `inbox_id`, sans nom) ; inconnu ou sans droit → `mesh_stop_refused` ; `mesh:stop merci` → refus « nom réservé » ; jamais transféré ni confirmé par SMS ; `mesh allow … stop` refusé ; canal du nœud nommé `direct` ou `stop` marqué réservé
- [X] T024 [US2] Écrire `TestMeshStatus` (cas 027) puis étendre `mesh status` dans `mesh_cli.go` : lignes `réponses`, `confiance`, `sms mesh`, `derniers`, `lien` de contracts/cli.md ; nom et numéro de l'auteur d'un `mesh:stop` affichés ici seulement, masqués avec `--mask` ; `--json` (`replies`, `trusted`, `link`)
- [X] T025 [P] [US2] Écrire `mesh_api_test.go` (cas 027) puis `mesh_api.go` et `api.go` (contracts/api.md) : champs ajoutés à `GET /mesh` (sans contact), `GET /mesh/trusted`, `GET /mesh/replies` (sans texte, `result`, `limit` ≤ 500), `mesh_rx_id` dans `/messages`, `dest` / `reply_to` / `emoji` dans `/mesh/messages` ; aucune écriture (405) ; aucune connexion au nœud ; `openapi.json` à jour
- [X] T026 [P] [US2] Écrire le test puis afficher l'origine mesh en CLI (FR-008) dans `queue_cli.go` (`pendingRow`, `historyRow`) : marque `mesh !0000000b` pour un SMS dont `sms.mesh_rx_id` n'est pas NULL (data-model.md `SMS né du mesh.mesh_rx_id`), `mesh_rx_id` et `mesh_node` dans `--json` ; tests dans `queue_cli_test.go`
- [X] T027 [P] [US2] Démo (research.md R14) dans `demo.go`, `demo_traffic.go` et `mesh_sim.go` : nœud de confiance simulé `!00de0001` « Poche (démo) », `@equipe` autorisé au direct, SMS `mesh: …` dans le trafic, réponse à un transfert direct sur deux après 5 à 20 s ; garde-fou dans `demo_test.go` : aucune ouverture réseau ni série, aucun SMS réel (FR-017)

**Checkpoint**: les deux histoires fonctionnent et sont observables en CLI, API et démo.

## Phase 5: Polish & Cross-Cutting

- [X] T028 [P] README : section « Répondre depuis Meshtastic » (sécurité par clé publique, `mesh trust` et empreinte, `mesh on --replies`, fenêtre, plafonds, `mesh:stop`, accusés, limites, démo) ; aide de `bsms mesh` dans `cli.go`
- [X] T029 [P] `docs/mesh-banc.md` : config `Lora: Module: sim` au lieu de `-s`, `ignore_mqtt` réglé seul puis vérifié, échange de NodeInfo, piège « legacy DM », et réglages des nœuds stockés dans le conteneur (redémarrer plutôt que recréer) (research.md R15)
- [X] T030 `gofmt -l .` vide, `go vet ./...`, `go test -p 1 -count=1 .`, `CGO_ENABLED=0 go build` pour amd64, arm64 et armv7
- [X] T031 Valider quickstart.md étapes 0 à 4 sur le banc (mesh-c/mesh-d en `Lora: Module: sim`), y compris l'affichage de ⏳ dans l'appli à travers le pont MQTT (SC-001, vérification manuelle) ; l'étape 5 (auto-test réel) est laissée à l'utilisateur (constitution IV)
  - Fait (2027-01-02) : étapes 0 à 2 validées sur le banc (ignore_mqtt faux sur mesh-c/mesh-d, `mesh trust !0000000d` montre la clé de la liste des nœuds, nœud inconnu → code 2, `mesh status` conforme).
  - Étape 3 : démo de 15 min, `/mesh/trusted` montre `!00de0001` ; refus `mesh:famille` hors équipe journalisés (mesh_refused). Aucun direct tiré au sort sur 13 SMS : la chaîne complète (mesh_sent → mesh_rx_queued → SMS) est couverte par TestDemoMeshReplies et TestServeMeshReply.
  - Étape 4 : couverte par les tests automatiques.
  - Restent à l'utilisateur : l'affichage de ⏳ dans l'appli (téléphone requis) et l'étape 5.

## Dependencies & Execution Order

- Phase 1 → Phase 2 → US1 → US2.
- Phase 2 : T002 → T003 ; T004 avant T005, T006, T008, T010 ; T007 avant T008, T009 ; T009 → T010 → T011.
- US1 : T012 → T013 ; T014, T015, T016 → T017 → T018 → T019.
- US2 dépend de `meshReceive` (T017) pour T022 et de `meshRoute` (T013) pour T023. T020, T021 et T024 touchent `mesh_cli.go` : à faire en séquence.
- Polish après les deux histoires.

## Parallel Opportunities

- Phase 2 : T002, T005, T006 en parallèle (après T004 pour T005, T006) ; T007 en parallèle de T003.
- US1 : T014, T015, T016 (écriture des tests) en parallèle, même fichier mais sections indépendantes si écrites d'un coup.
- US2 : T025 (API), T026 (CLI queue) et T027 (démo) en parallèle de T020 à T024.
- Polish : T028 et T029 en parallèle.

## Implementation Strategy

1. MVP : phases 1, 2, puis US1 (aller et retour avec le faux nœud). Les réglages de confiance et
   de réponses sont écrits directement par les tests.
2. US2 : commandes, plafonds, `mesh:stop`, statut, API, démo.
3. Polish, quickstart, PR, CI verte, « go » de l'utilisateur, fusion squash, étiquette.
