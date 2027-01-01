# Research: Transfert des SMS vers un réseau Meshtastic

Sources : protobufs officiels `meshtastic/protobufs` (`mesh.proto`, `channel.proto`,
`portnums.proto`), banc de test #82 (deux `meshtasticd -s`, MQTT, appli Android), code de bsms.

## R1 — Protocole du nœud, codé à la main

- **Decision**: encoder et décoder les seuls messages utiles avec
  `google.golang.org/protobuf/encoding/protowire` (module déjà présent en indirect, promu en
  direct) :

  | Message | Champs utilisés |
  |---|---|
  | `ToRadio` | `packet`=1 (MeshPacket), `want_config_id`=3, `disconnect`=4 |
  | `MeshPacket` | `to`=2 (fixed32, `0xFFFFFFFF` = diffusion), `channel`=3 (index), `decoded`=4 (Data), `id`=6 (fixed32), `hop_limit`=9, `want_ack`=10 (faux) |
  | `Data` | `portnum`=1 (`TEXT_MESSAGE_APP` = 1), `payload`=2 |
  | `FromRadio` | `my_info`=3, `config_complete_id`=7, `rebooted`=8, `channel`=10, `queueStatus`=11 ; le reste est ignoré |
  | `MyNodeInfo` | `my_node_num`=1 |
  | `Channel` | `index`=1, `settings`=2, `role`=3 (0 désactivé, 1 principal, 2 secondaire) |
  | `ChannelSettings` | `name`=3 seulement (`psk`=2 jamais lu : FR-016) |
  | `QueueStatus` | `res`=1, `free`=2, `maxlen`=3, `mesh_packet_id`=4 |

  Champs inconnus sautés (`protowire.ConsumeFieldValue`) : tolérant aux versions du firmware.
- **Rationale**: FR-001 (aucun programme externe) ; pas de code généré ni de fichier `.proto`
  embarqué ; environ 200 lignes testables. Aucun nouveau module (principe de dépendances).
- **Alternatives considered**: code généré `protoc-gen-go` depuis les protobufs Meshtastic (des
  milliers de lignes, mises à jour à suivre) ; bibliothèque Go tierce Meshtastic (peu maintenue,
  dépendances en plus) ; CLI Python `meshtastic` (FR-001, SC-005).

## R2 — Trame et liens

- **Decision**: trame commune `0x94 0xC3`, longueur sur 2 octets big-endian (≤ 512), puis le
  protobuf. Une interface `meshLink` (`io.ReadWriteCloser` + nom) avec deux ouvertures :
  - **TCP** : `net.Dialer` vers `host:port` (4403 par défaut), délai `--timeout` ;
  - **série** : `open(O_RDWR|O_NOCTTY)`, mode brut 115200 bauds 8N1 par `unix.IoctlGetTermios`
    / `IoctlSetTermios` (`golang.org/x/sys/unix`, déjà direct), puis 32 octets `0xC3` pour
    réveiller l'API série du firmware avant la première trame.
  Le lecteur resynchronise sur `0x94 0xC3` et ignore le texte de débogage que le firmware écrit
  sur le port série entre les trames.
- **Rationale**: FR-002 (même protocole sur les deux liens), pur Go, `CGO_ENABLED=0`.
- **Alternatives considered**: bibliothèque série (`go.bug.st/serial`, `tarm/serial`) : inutile
  pour Linux seul, dépendance en plus.

## R3 — Réglage du nœud

- **Decision**: un seul réglage `mesh.node`. Une valeur qui commence par `/` est un port série
  (`/dev/ttyACM0`, `/dev/serial/by-id/…`) ; sinon `hôte[:port]`. Erreurs d'ouverture traduites :
  `EACCES` → « accès refusé au port série : ajoute ton compte au groupe dialout (ou uucp), puis
  reconnecte-toi » ; `ENOENT` → « appareil absent » ; `EBUSY` → « port déjà ouvert par un autre
  programme ». `mesh status` signale une adresse TCP qui n'est pas locale (boucle locale).
- **Rationale**: FR-002, US1 scénario 9, hypothèse de sécurité TCP.

## R4 — Session à la demande

- **Decision**: une session = ouvrir le lien, `want_config_id` = nonce aléatoire, lire jusqu'à
  `config_complete_id` égal au nonce (au plus 10 s) en retenant `my_node_num` et les canaux,
  envoyer, puis `disconnect` et fermer. Une session sert toute une passe (les morceaux `k/n`
  espacés de 10 s restent sur la même connexion), puis libère le lien.
  Un verrou `flock` `<base>.mesh.lock` sérialise les sessions de `serve` et de la CLI (un seul
  client TCP, un seul ouvreur série) ; la CLI attend le verrou au plus `--timeout`.
- **Rationale**: FR-002b (Q3) ; `meshtasticd` coupe le client précédent.
- **Alternatives considered**: connexion permanente : prive l'appli du nœud TCP (écartée en
  clarification).

## R5 — « Remis au nœud » et résultat inconnu

- **Decision**: chaque morceau porte un `id` aléatoire non nul. Après écriture, attendre un
  `FromRadio.queueStatus` dont `mesh_packet_id` vaut cet `id` (au plus 15 s) :
  - `res` = 0 → `sent` (« remis au nœud ») ;
  - `res` ≠ 0 → refus du nœud (file radio pleine…) : le morceau redevient `pending`, nouvel essai
    à la passe suivante (rien n'a été accepté, pas de risque de doublon) ;
  - lien coupé ou délai dépassé après l'écriture → `unknown`, jamais renvoyé (principe III) ;
    les morceaux suivants du même texte restent en attente et partent normalement.
  Avant l'écriture (ouverture, configuration impossible) → le morceau reste `pending`
  (« nœud injoignable », code 4 pour la CLI).
  État `sending` écrit en base avant l'écriture sur le lien : un arrêt brutal pendant l'envoi
  laisse `sending`, converti en `unknown` au démarrage suivant (comme les SMS).
- **Rationale**: FR-006, principe III ; vérifié sur le banc (un `queueStatus` par paquet
  accepté).

## R6 — Canaux : copie et correspondance nom → index

- **Decision**: table `mesh_channel` remplacée en entier à chaque session (index, nom, rôle,
  date de lecture ; jamais la clé). Clé de correspondance = nom en minuscules. Le canal principal
  (index 0, rôle principal) a souvent un nom vide : il est désigné par `pub` et affiché avec le
  nom du préréglage quand le nom est vide (« LongFast » par défaut). L'index est résolu **à
  l'envoi**, dans la session : un nom disparu → morceaux `refused` (« canal inconnu »).
  À la réception d'un SMS, la copie sert à refuser tôt un canal inconnu ; si la copie est vide
  (jamais lue), le message est mis en file et vérifié à l'envoi.
- **Rationale**: FR-004, cas limite « canaux renommés » ; les droits suivent le nom (R7).

## R7 — Droits (RBAC) et expéditeur

- **Decision**: table `mesh_right` : exactement un de `contact_id` / `group_id` (CHECK), clés
  étrangères `ON DELETE CASCADE`, `channel` (clé minuscule). Droits effectifs d'un contact =
  droits directs ∪ droits des groupes dont il est membre (`group_member`), calculés à chaque SMS.
  L'expéditeur est résolu par `resolveSender` (inbox.go) dans la transaction de réception :
  aucun contact → refus « expéditeur inconnu » ; plusieurs contacts → refus « expéditeur
  ambigu » (clarification, #84) ; un contact → droits.
- **Rationale**: FR-007, FR-012 ; la cascade retire les droits avec le contact ou le groupe,
  le retrait d'un groupe retire les droits hérités sans rien écrire.

## R8 — Routage dans la transaction de réception

- **Decision**: dans `insertReceived` (inbox.go), pour un SMS nouveau : si le texte, espaces de
  tête ignorés, commence par `mesh:` (casse ignorée), `meshRoute` décide dans la même
  transaction : transfert actif et SMS reçu après l'activation (`received_at` ≥ `mesh.since`,
  échéance non passée), canal non vide, texte non vide, expéditeur unique et autorisé, canal
  connu → morceaux insérés dans `mesh_message` + événement `mesh_enqueued` ; sinon événement
  `mesh_refused` (niveau warn) avec la cause. Le SMS reste dans la boîte de réception.
  Vaut pour toute relève (`serve`, `bsms inbox fetch`).
- **Rationale**: atomicité (un SMS reçu n'est jamais perdu ni mis deux fois en file, même
  empreinte), même modèle que `applyStop`.

## R9 — Découpage

- **Decision**: `meshChunks(name, text, maxParts)` : limite 233 octets UTF-8 par message ;
  découpe en graphèmes avec `github.com/clipperhouse/uax29/v2` (déjà indirect via lipgloss,
  promu direct) ; coupe au dernier espace si elle tombe dans la seconde moitié du morceau, sinon
  entre deux graphèmes. Le premier morceau commence par `Nom : ` ; numérotation `k/n ` en tête
  quand n > 1, comptée dans les 233 octets. Au-delà de `mesh.max_parts`, le dernier morceau
  finit par `… [tronqué, N car. restants]` (N en caractères) ; événement `mesh_truncated`.
- **Rationale**: FR-005, SC-006 ; emoji composés jamais coupés ; aucun nouveau module.
- **Alternatives considered**: découpe par runes : coupe 👨‍👩‍👧.

## R10 — File mesh et passe

- **Decision**: `meshPass` : sous le verrou mesh, (1) `expired` pour les morceaux `pending` dont
  l'échéance (mise en file + `mesh.ttl`, 6 h) est passée ; (2) si le débit horaire
  (`mesh.rate`, 20 morceaux `sent` sur l'heure glissante) est atteint : attente, événement
  `mesh_rate_limited` une seule fois par blocage, puis `mesh_resumed` ; (3) sinon session,
  morceaux pris dans l'ordre (`id`), espacés d'au moins `mesh.spacing` (10 s) depuis le dernier
  `sent_at`. `serve` lance une goroutine `meshLoop` (vérifie la file chaque seconde tant
  qu'elle n'est pas vide ; nœud injoignable → nouvel essai après 1 min ; `mesh_node_lost` au
  premier échec, `mesh_node_back` au premier succès). `mesh off` annule les morceaux en attente
  venus de SMS (`cancelled`) ; ceux de `mesh send` restent.
- **Rationale**: FR-010, FR-002b, SC-004 ; analogue à `networkLoop` et à la passe SMS.

## R11 — `mesh send` et relève en CLI

- **Decision**: `bsms mesh send` met en file (origine `send`, sans droit), puis : si `serve`
  tourne sur la base (verrou `serve.lock` tenu), suit l'état en base ; sinon fait lui-même une
  passe. Attente au plus `--timeout`, qui doit couvrir l'espacement des morceaux. `bsms inbox
  fetch` sans `serve` fait une passe mesh si la relève a mis des messages en file (principe VI).
- **Rationale**: même modèle que `send` depuis la 022.

## R12 — Codes de sortie

- **Decision**: 0 tout remis ; 1 refusé (canal inconnu au moment de l'envoi) ; 2 usage ou
  réglage manquant ; 3 au moins un morceau `unknown` ; 4 au moins un morceau encore en attente
  (nœud injoignable, port série inaccessible, débit, délai). `errPending` réutilisé ; spec
  FR-014 alignée.

## R13 — Événements

- **Decision**: famille `mesh_*` dans `eventNames`/`eventKinds` : `mesh_enabled`,
  `mesh_disabled`, `mesh_enqueued`, `mesh_sent`, `mesh_unknown` (error), `mesh_truncated`,
  `mesh_rate_limited`, `mesh_resumed`, `mesh_refused`, `mesh_node_lost`, `mesh_node_back`,
  `mesh_expired`, `mesh_cancelled`, `mesh_rights_changed` ; symbole commun `⌁`. Migration 8 :
  `event.channel TEXT`. Origine : `inbox_id` (SMS reçu) ou source `cli`/`serve` ; `ref` =
  id du message mesh ; `count` = morceaux ; cause ≤ 200 caractères. Jamais de nom, de numéro ni
  de texte (principe II). `bsms events --name` accepte un `*` final (`--name 'mesh_*'`), l'API
  `/events?name=mesh_*` aussi.

## R14 — API en lecture seule

- **Decision**: routes authentifiées `GET /mesh`, `/mesh/channels`, `/mesh/rights`,
  `/mesh/messages` (sans texte), documentées dans `openapi.json`. Lecture de la base seulement,
  jamais de session avec le nœud. Aucune écriture (#86).

## R15 — Démo et tests

- **Decision**: base de démo → `simNode` en mémoire (canaux LongFast, `famille`, `bsms-prive` ;
  accepte tout, `queueStatus` immédiat) ; `mesh.node` ignoré, aucune ouverture réseau ni série
  (FR-015). Tests : faux nœud sur `127.0.0.1:0` parlant la trame, avec modes « injoignable »,
  « coupure après écriture », « refus `res`≠0 », « canal renommé », « texte de débogage sur le
  lien ». Ouverture série testée par ses erreurs (chemin absent, droits). Numéros fictifs
  `+6870000xx`.

## R16 — Constitution

- **Decision**: amendement MINEUR 1.4.0 du principe I, dans un commit dédié en tête
  d'implémentation : bsms peut ouvrir une connexion **sortante** vers un nœud Meshtastic
  configuré explicitement (USB série, ou TCP, boucle locale recommandée), désactivée par défaut ;
  il n'écoute jamais pour le mesh ; la démo n'émet jamais.
