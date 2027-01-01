# Tasks: Transfert des SMS vers un réseau Meshtastic

**Input**: Design documents from `specs/025-mesh-forward/`
**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/cli.md, contracts/api.md, quickstart.md

**Tests**: demandés par la constitution (IV) : tests Go avec le faux nœud (127.0.0.1:0) et le faux téléphone, écrits avant le code de chaque partie. Numéros fictifs `+6870000xx`, aucun nœud réel, aucun SMS réel.

**Préalable** : #84 (numéro unique dans le carnet) livré avant d'attaquer l'implémentation (décision de l'utilisateur). La règle « expéditeur ambigu » (R7) reste nécessaire pour les bases anciennes.

## Format: `[ID] [P?] [Story] Description`

## Phase 1: Setup

- [ ] T001 Amender `.specify/memory/constitution.md` en 1.4.0 (MINEUR) dans un commit dédié, avec le Sync Impact Report : principe I, connexion **sortante** vers un nœud Meshtastic configuré explicitement (USB série, ou TCP avec boucle locale recommandée), désactivée par défaut, jamais d'écoute, jamais d'émission en démo (research.md R16)
- [ ] T002 Vérifier que `google.golang.org/protobuf` et `github.com/clipperhouse/uax29/v2` passent d'indirects à directs dans `go.mod` dès leur premier import (`go mod tidy`), sans nouveau module (`git diff go.sum` : aucune ligne ajoutée) (research.md R1, R9)

## Phase 2: Foundational (bloque toutes les histoires)

- [ ] T003 [P] Écrire `mesh_proto_test.go` : aller-retour `ToRadio` (`packet`, `want_config_id`, `disconnect`), `MeshPacket` (`to` 0xFFFFFFFF, `channel`, `id`, `decoded` portnum 1), décodage `FromRadio` (`my_info`, `channel`, `config_complete_id`, `rebooted`, `queueStatus`), champs inconnus sautés, `ChannelSettings.psk` jamais décodé ni exposé (FR-016) (research.md R1)
- [ ] T004 Implémenter `mesh_proto.go` avec `protowire` selon le tableau de research.md R1 ; T003 vert
- [ ] T005 [P] Écrire `mesh_chunk_test.go` : ≤ 233 octets UTF-8 par morceau, `Nom : ` sur le premier seul, `k/n ` en tête si n > 1 et compté, coupe au dernier espace dans la seconde moitié, emoji composé 👨‍👩‍👧 jamais coupé, 600 caractères → 3 morceaux (SC-006), troncature `… [tronqué, N car. restants]` au-delà de `max_parts` (1 et 8 testés), 160 « é » → 2 morceaux (research.md R9)
- [ ] T006 Implémenter `meshChunks` dans `mesh_chunk.go` avec `uax29/v2` ; T005 vert
- [ ] T007 Écrire `mesh_store_test.go` puis la migration 8 dans `store.go` et `mesh_store.go` : tables `mesh_message` (data-model.md `Message mesh.origin`, `Message mesh.inbox_id` ON DELETE SET NULL, `Message mesh.state`, `Message mesh.part`, `Message mesh.parts`, `Message mesh.text`, `Message mesh.cause`, index `(state, id)` et `(sent_at)`), `mesh_channel` (`Canal connu.idx`, `Canal connu.key` UNIQUE, `Canal connu.role`), `mesh_right` (`Droit mesh.contact_id` / `Droit mesh.group_id` CASCADE, CHECK exactement un, index uniques partiels), colonne `event.channel` (data-model.md `Événement.channel`) ; tests : migration sur une base 7, contraintes refusées (état inconnu, droit sans cible ou à deux cibles, doublon), cascade à la suppression d'un contact et d'un groupe, `inbox_id` à NULL après purge de la boîte
- [ ] T008 [P] Ajouter à `knownSettings` (`contacts.go`) `mesh.node`, `mesh.channel`, `mesh.max_parts`, `mesh.rate`, `mesh.spacing`, `mesh.ttl` avec les validations de data-model.md (`État et réglages.mesh.node` … `État et réglages.mesh.ttl`) ; `bsms config set mesh.enabled|mesh.since|mesh.until` refusé (code 2, « utilise bsms mesh on/off ») ; tests dans `contacts_cli_test.go`
- [ ] T009 [P] Famille d'événements `mesh_*` dans `journal.go` (noms, libellés « mesh … », niveaux, symbole `⌁`, research.md R13), champ `Channel` dans `event` (`queue.go`) lu et écrit avec la colonne ; `bsms events --name 'mesh_*'` (`events_cli.go`) et `/events?name=mesh_*` (`api.go`) acceptent un `*` final ; tests dans `events_cli_test.go` et `api_test.go`
- [ ] T010 Écrire le faux nœud dans `mesh_sim.go` : serveur de trames sur `127.0.0.1:0` et nœud en mémoire (démo), canaux configurables, modes « injoignable », « coupure après écriture », « `res` ≠ 0 », « canal renommé », « texte de débogage entre les trames », « client précédent coupé », journal des paquets reçus (research.md R15)
- [ ] T011 Écrire `mesh_link_test.go` : trame `0x94 0xC3` + longueur, resynchronisation après texte parasite, session `want_config_id` → `my_node_num` et canaux (principal sans nom → `pub`, désactivés ignorés), envoi avec attente du `queueStatus` du bon `mesh_packet_id` (`sent`), `res` ≠ 0 (pas accepté), coupure après écriture (inconnu), délais (config 10 s, accusé 15 s, raccourcis en test), `disconnect` envoyé à la fin (research.md R2, R4, R5, R6)
- [ ] T012 Implémenter `mesh_link.go` (interface `meshLink`, ouverture TCP `hôte[:4403]`, session, envoi) ; T011 vert
- [ ] T013 [P] Implémenter `mesh_serial.go` : `open(O_RDWR|O_NOCTTY)`, termios brut 115200 8N1 (`x/sys/unix`), 32 octets `0xC3` de réveil ; erreurs `EACCES` / `ENOENT` / `EBUSY` traduites (research.md R3) ; tests dans `mesh_link_test.go` sur un chemin absent et un fichier sans droit (aucun vrai port série)
- [ ] T014 Écrire `mesh_pass_test.go` puis `mesh_pass.go` : verrou `<base>.mesh.lock` (flock, attente bornée), `sending` restant → `unknown`, expiration (`Message mesh.deadline`, `mesh.ttl`), débit sur l'heure glissante (`mesh.rate`) avec un seul `mesh_rate_limited` par blocage puis `mesh_resumed`, espacement (`mesh.spacing`) depuis le dernier `sent_at`, résolution nom → index à l'envoi (canal disparu → `refused`), copie `mesh_channel` remplacée à chaque session, `mesh_node_lost` au premier échec et `mesh_node_back` au premier succès, transitions de data-model.md `Message mesh.state` (research.md R5, R6, R10)

**Checkpoint**: protocole, file et passe testés avec le faux nœud.

## Phase 3: User Story 1 - Envoyer un message sur le mesh depuis bsms (P1) 🎯 MVP

**Goal**: `bsms mesh send` (contracts/cli.md, research.md R11, R12).

**Independent Test**: avec le faux nœud, `bsms mesh send --channel pub "Hello world from github.com/adriens/bsms"` : paquet reçu sur l'index 0, portnum 1, « remis au nœud », code 0, aucun programme externe lancé.

- [ ] T015 [US1] Écrire `TestMeshSend` dans `mesh_cli_test.go` : scénarios US1 1 à 9 (pub, canal privé, canal inconnu → code 2 + liste, ni `--channel` ni `mesh.channel` → code 2, texte long en `k/n` dans l'ordre, entrée standard `-`, nœud injoignable → code 4 et message en file, `mesh.node` absent → code 2, `--json`, port série refusé → code 4 + consigne du groupe), `--dry-run` (rien en file, découpage affiché), coupure après écriture → code 3 sans renvoi, `serve` actif (verrou tenu) → suivi en base, `--mask`
- [ ] T016 [US1] Implémenter `bsms mesh send` dans `mesh_cli.go` et l'enregistrer dans `cli.go` : choix du canal, validation sur la copie puis relecture (contracts/cli.md étape 2), mise en file (`Message mesh.origin` = `send`), passe ou suivi de `serve`, sorties texte et JSON, codes (research.md R12, `errPending`) ; T015 vert
- [ ] T017 [US1] Démo : avec une base de démo, `mesh_sim.go` fournit le nœud en mémoire et `mesh.node` est ignoré, sans aucune ouverture réseau ni série (FR-015) ; garde-fou ajouté dans `demo_test.go`

**Checkpoint**: MVP, envoi manuel sur le banc #82.

## Phase 4: User Story 2 - Transférer les SMS reçus qui commencent par `mesh:` (P2)

**Goal**: routage dans la transaction de réception, envoi par `serve` (research.md R7, R8, R10, R11).

**Independent Test**: transfert actif, `maman` autorisée sur `famille` ; SMS fictif de maman `mesh:famille Tu es bien arrivé ?` → le faux nœud reçoit `Maman : Tu es bien arrivé ?` sur l'index de `famille` ; sans préfixe et `#JO2027 trop bien` : rien.

- [ ] T018 [US2] Écrire `mesh_route_test.go` : préfixe (casse, espaces de tête, `mesh:` au milieu ignoré, canal ou texte vide), transfert inactif, SMS reçu avant `mesh.since` ou après `mesh.until`, expéditeur inconnu, **expéditeur ambigu** (deux contacts, même numéro, l'un autorisé) refusé, droit direct, droit hérité d'un groupe, `pub` sans droit refusé, canal absent de la copie refusé, copie vide → mis en file, format `Nom : texte` (`contact.label()`), troncature → `mesh_truncated`, événements `mesh_enqueued` / `mesh_refused` avec `inbox_id`, canal et cause sans nom ni numéro ni texte (SC-003), SMS déjà connu (même empreinte) jamais remis en file
- [ ] T019 [US2] Implémenter dans `mesh_route.go` l'analyse du préfixe (data-model.md « Préfixe d'un SMS reçu »), les droits effectifs (requête de data-model.md, `Droit mesh.channel`) et `meshRoute(tx, rec, id, sender, at, text)` ; appeler `meshRoute` depuis `insertReceived` (`inbox.go`) pour un SMS nouveau, dans la même transaction ; T018 vert
- [ ] T020 [US2] Ajouter la goroutine `meshLoop` à `serve` (`serve.go`) : passe chaque seconde tant que la file n'est pas vide, nouvel essai après 1 min si le nœud est injoignable, arrêt propre ; test dans `serve_test.go` (SMS reçu → paquet au faux nœud ; nœud coupé puis revenu → envoyé ; redémarrage de `serve` sans perte, SC-004)
- [ ] T021 [P] [US2] `bsms inbox fetch` sans `serve` fait une passe mesh si la relève a mis des messages en file (`inbox_fetch_cli.go`, research.md R11) ; test dans `inbox_fetch_cli_test.go`
- [ ] T022 [P] [US2] Trafic de démo : quelques SMS `mesh:` (autorisé, non autorisé, sans préfixe) dans `demo_traffic.go`, droits et canaux de démo dans `demo.go` ; test dans `demo_test.go`

**Checkpoint**: transfert de bout en bout avec le faux téléphone et le faux nœud.

## Phase 5: User Story 3 - Activer, limiter et suivre le transfert (P2)

**Goal**: `mesh on/off/status/allow/deny/rights` et API en lecture seule (contracts/cli.md, contracts/api.md, FR-011, FR-012, FR-017).

**Independent Test**: `bsms mesh allow maman famille`, `bsms mesh on --until 1m` : `status` montre l'échéance et les droits ; après l'échéance, `mesh_disabled` (cause « échéance ») et un SMS `mesh:` est refusé.

- [ ] T023 [US3] Écrire `TestMeshOnOff`, `TestMeshRights`, `TestMeshStatus` dans `mesh_cli_test.go` : `on` / `on --until` (durée, date) / `off` idempotents et persistants (`État et réglages.mesh.enabled`, `.mesh.since`, `.mesh.until`), avertissement sans droit ou sans `mesh.node`, échéance → désactivation seule + événement, `off` annule les morceaux en attente venus de SMS (`cancelled`) mais pas ceux de `send` ; `allow`/`deny` (contact, groupe, cible inconnue → code 2, numéro refusé, `pub` explicite, canal absent accepté avec avertissement, déjà présent/absent sans effet), `mesh_rights_changed` sans alias ; `rights` (direct, `via @groupe`, absent du nœud, numéro partagé signalé), retrait d'un membre du groupe et suppression d'un contact ; `status` en ligne et `--offline`, adresse non locale signalée, nœud injoignable → code 0 avec la cause, `--json`
- [ ] T024 [US3] Implémenter `mesh on/off` dans `mesh_cli.go` et le contrôle d'échéance dans `meshRoute` et `meshLoop` (`mesh_pass.go`) ; événements `mesh_enabled`/`mesh_disabled`
- [ ] T025 [US3] Implémenter `mesh allow/deny/rights` dans `mesh_cli.go` (`findGroup`, contacts par alias, `mesh_store.go`)
- [ ] T026 [US3] Implémenter `mesh status` dans `mesh_cli.go` (session courte sauf `--offline`, résumé de la file et du débit)
- [ ] T027 [P] [US3] Écrire `mesh_api_test.go` puis `mesh_api.go` : `GET /mesh`, `/mesh/channels` (sans clé), `/mesh/rights`, `/mesh/messages` (sans texte, `state`, `limit` ≤ 500), authentification requise, masquage, aucune session avec le nœud (faux nœud : zéro connexion), aucune méthode d'écriture (405) ; routes ajoutées à la table de `api.go` et à `openapi.json` (contracts/api.md)

**Checkpoint**: toutes les histoires fonctionnent et sont observables.

## Phase 6: Polish & Cross-Cutting

- [ ] T028 Effacer les `mesh_message` terminés avec la rétention de l'historique (nettoyage périodique de `serve` et `queue prune`), test dans `mesh_store_test.go`
- [ ] T029 [P] README : section « Transfert Meshtastic » (USB série recommandé et groupe `dialout`/`uucp`, TCP en boucle locale et son risque, droits, `mesh:`, limites 233 octets / 3 morceaux / 20 par heure / 10 s / 6 h, démo, API en lecture seule, lien vers le banc #82) ; aide de `bsms` (`cli.go` : mention de `mesh`)
- [ ] T030 `gofmt -l .` vide, `go vet ./...`, `go test -p 1 -count=1 .`, `CGO_ENABLED=0 go build` pour amd64, arm64 et armv7
- [ ] T031 Valider quickstart.md sur le banc #82 (TCP) : étapes 1 à 6 ; scénarios USB et réels laissés à l'utilisateur (constitution IV)

## Dependencies & Execution Order

- Phase 1 → Phase 2 → US1 → US2 et US3. US2 et US3 sont indépendantes l'une de l'autre, mais US3 (T024) touche `meshRoute` créé en T019 : faire T019 avant T024.
- Dans la phase 2 : T003 → T004 ; T005 → T006 ; T007 avant T008, T009, T014 ; T010 → T011 → T012 → T014 ; T013 après T012.
- Polish après toutes les histoires.

## Parallel Opportunities

- Phase 2 : T003, T005 et T008/T009 (après T007) en parallèle ; T013 en parallèle de T014.
- US2 : T021 et T022 en parallèle après T019.
- US3 : T027 (API) en parallèle de T024–T026.

## Implementation Strategy

1. MVP : phases 1, 2, puis US1. Validation manuelle `mesh send` sur le banc #82, livrable seul.
2. US2 (transfert), puis US3 (pilotage, API), chacune testée seule.
3. Polish, quickstart, PR, CI verte, « go » de l'utilisateur, fusion, étiquette.
