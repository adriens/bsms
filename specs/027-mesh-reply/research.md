# Research: Répondre depuis Meshtastic par SMS

Sources :
- protobufs officiels `meshtastic/protobufs` (`mesh.proto`, `portnums.proto`) ;
- code du firmware **v2.7.26.54e0d8d** (celui des conteneurs du banc) : `src/mesh/Router.cpp`,
  `src/mesh/NodeDB.cpp`, `src/mqtt/MQTT.cpp`, `src/platform/portduino/PortduinoGlue.cpp` ;
- sondes sur le banc podman (2027-01-02) : deux nœuds `meshtasticd` jetables (mesh-c `!0000000c`,
  mesh-d `!0000000d`) reliés par NanoMQ, lus et pilotés avec la bibliothèque Python `meshtastic`
  (pour la sonde seulement) ;
- code de la 025 (`mesh_*.go`).

## R1 — Champs protobuf en plus de la 025

- **Decision**: étendre `mesh_proto.go` (toujours `protowire`, aucun module nouveau) :

  | Message | Champs ajoutés |
  |---|---|
  | `ToRadio` | `heartbeat`=7 (message vide, garde la connexion ouverte) |
  | `MeshPacket` | `from`=1 (fixed32), `want_ack`=10 (vrai pour un message direct), `rx_time`=7 (fixed32), `via_mqtt`=14, `public_key`=16 (32 octets), `pki_encrypted`=17 (bool) |
  | `Data` | `request_id`=6 (fixed32, accusé `ROUTING_APP`), `reply_id`=7 (fixed32), `emoji`=8 (fixed32, 1 = réaction) |
  | `FromRadio` | `packet`=2 (MeshPacket reçu), `node_info`=4 |
  | `NodeInfo` | `num`=1, `user`=2 |
  | `User` | `long_name`=2, `short_name`=3, `public_key`=8 |
  | `PortNum` | `ROUTING_APP`=5 (reconnu pour l'ignorer ou noter l'accusé) |

- **Rationale**: les sondes l'ont montré sur le banc. Un message direct reçu par le client TCP
  contient `pkiEncrypted: true`, `publicKey` (les 32 octets de l'émetteur) et `replyId` pour une
  réponse. Une réaction arrive avec `emoji: 1` et `replyId`, toujours chiffrée par clé publique.
- **Alternatives considered**: code généré (écarté en 025, R1) ; lire la clé dans `node_info`
  seulement (insuffisant : c'est le paquet lui-même qui dit s'il a été déchiffré par clé publique).

## R2 — Authentification d'un message direct

- **Decision**: un paquet reçu n'est traité comme message direct que si **toutes** ces
  conditions sont vraies :
  1. `decoded.portnum` = 1 ;
  2. `to` = le numéro du nœud de bsms ;
  3. `from` ≠ ce numéro ;
  4. `pki_encrypted` = vrai ;
  5. `len(public_key)` = 32 ;
  6. `from` est un nœud de confiance ;
  7. `public_key` est égale **octet pour octet** à la clé retenue par `bsms mesh trust`.

  Si la condition 1, 2 ou 3 manque (message de canal, message d'un autre nœud, écho), le paquet
  est ignoré **sans événement** : c'est la conversation normale du mesh. Si la condition 4, 5, 6 ou
  7 manque, c'est un refus journalisé, sans accusé.
- **Rationale**, tirée du firmware 2.7.26 :
  - `Router.cpp` (`perhapsDecode`) : le firmware tente d'abord un déchiffrement par clé publique.
    S'il réussit, il met `pki_encrypted = true` et recopie dans `public_key` la clé de l'émetteur
    **telle qu'elle est dans sa NodeDB**. Un message direct texte déchiffré par la clé d'un canal
    est **rejeté** par le firmware (« Rejecting legacy DM »), sauf en mode radioamateur. Observé
    sur le banc.
  - `NodeDB.cpp` (`updateUser`) : une NodeInfo qui annonce une clé différente de celle déjà
    connue est ignorée (« Public Key mismatch, dropping NodeInfo »). Le nœud retient donc la
    première clé vue.
  - bsms garde sa propre clé retenue en plus, comme défense en profondeur. Elle couvre le cas
    d'une NodeDB effacée (réinitialisation du nœud, nœud remplacé) qui réapprendrait une autre clé.
- **Alternatives considered**:
  - se fier à `from` seul : usurpable, c'est le problème de départ ;
  - se fier au seul drapeau `pki_encrypted` : prouve le chiffrement, pas l'identité attendue ;
  - signatures applicatives dans le texte : l'appli ne sait pas les produire.

## R3 — Envoi des messages directs (transferts et accusés)

- **Decision**: un message direct est un `MeshPacket` avec :
  - `to` = le numéro du nœud de confiance ;
  - `channel` = 0 et `want_ack` = vrai ;
  - `pki_encrypted` = vrai et `public_key` = la clé retenue.

  Pour une réaction, on ajoute `reply_id` = l'identifiant du message de l'utilisateur et
  `emoji` = 1 ; la charge utile est l'emoji en UTF-8. Pour un texte de refus, on met `reply_id`
  seul. L'acceptation par le nœud se lit au `queueStatus`, comme en 025 (R5).
- **Rationale**: `Router.cpp` (`perhapsEncode`) :
  - un paquet émis par le nœud lui-même, vers un nœud unique, est chiffré par clé publique ;
  - si le client impose `pki_encrypted` avec une `public_key` différente de celle de la NodeDB,
    le firmware refuse (`PKI_FAILED`) et **n'émet rien**. La clé retenue par bsms est donc
    vérifiée au moment de l'envoi aussi ;
  - clé de destination inconnue : le firmware refuse (`PKI_SEND_FAIL_PUBLIC_KEY`, « refusing to
    send legacy DM ») au lieu de tomber sur un chiffrement par canal.

  Ces refus arrivent par un `queueStatus` de `res` ≠ 0, ou par un paquet `ROUTING_APP` dont le
  champ `error_reason` est non nul : le morceau passe `refused`, et la cause est journalisée.
- **Accusé radio (FR-012, premier niveau)**: rien à faire côté bsms. Le firmware du nœud de bsms
  répond lui-même par un `ROUTING_APP` (`request_id` = le message reçu) à tout message direct
  `want_ack`. Observé sur le banc : l'émetteur reçoit l'accusé sans que le client du nœud
  destinataire intervienne.
- **Alternatives considered**: laisser le firmware choisir seul (sans `public_key`) : la clé
  retenue ne serait plus vérifiée à l'envoi.

## R4 — Connexion permanente pendant `serve`

- **Decision**: une goroutine `meshLink` remplace `meshLoop` quand **`serve` tourne, que le
  transfert est actif et qu'au moins un nœud de confiance est déclaré**. Elle fonctionne ainsi :
  1. Elle ouvre **une** session (`want_config`) et la garde, **sous le verrou
     `<base>.mesh.lock`** pendant toute sa durée.
  2. Un lecteur distribue les `FromRadio` :
     - les paquets reçus vont à `meshReceive` (R5 à R8) ;
     - les `node_info` mettent à jour la copie des nœuds (R11) ;
     - les `queueStatus` vont à l'envoi en cours.
  3. Chaque seconde, elle envoie la file mesh sur cette même session : accusés d'abord (R9),
     puis les morceaux, avec l'espacement, le débit et l'expiration de la 025.
  4. Toutes les 5 minutes sans trafic, elle envoie un `heartbeat`, comme la CLI Python.
  5. Si la connexion tombe : événement `mesh_node_lost`, nouvel essai chaque minute, puis
     `mesh_node_back` (événements de la 025).
  6. Si la condition d'ouverture cesse (transfert coupé, plus de nœud de confiance), elle se
     déconnecte proprement (`disconnect`) et rend la main à `meshLoop`.
- **Rationale**:
  - `meshtasticd` n'accepte **qu'un client TCP** : un nouveau client ferme le précédent (« Force
    close previous TCP connection », vu dans les journaux du banc). Sur un port série, il n'y a
    qu'un ouvreur. D'où une seule session, et le verrou.
  - La CLI (`mesh send`, `inbox fetch`) trouve déjà le verrou pris (`errMeshBusy`) et suit alors
    la progression de `serve` (025, R11). Le comportement de la CLI ne change donc pas.
  - **Écart à la spec (FR-001)** : la spec ouvrait la connexion seulement quand les réponses
    sont actives. Avec cette règle, un message reçu réponses coupées (`mesh:stop`, plafond du
    jour) ne serait jamais entendu, et l'accusé « réponses coupées » du scénario US2.4 serait
    impossible. Le transfert en direct (FR-006) profite aussi de la même connexion. La spec est
    alignée dans le même changement.
  - Les paquets reçus par le nœud pendant une coupure peuvent être perdus. Le firmware garde une
    petite file pour le client (`fromRadioQ`, « drop oldest » quand elle est pleine), sans
    garantie. La spec l'admet déjà.
- **Alternatives considered**:
  - sessions courtes répétées (toutes les 10 s) : un message arrivé entre deux sessions est
    perdu, et chaque ouverture relit toute la config ;
  - MQTT vers le broker du nœud : un réseau et un service de plus, et bsms devrait lire les
    clés pour déchiffrer (interdit, FR-016 de la 025) ;
  - écouter un port : interdit (principe I).

## R5 — Reconnaître une réponse

- **Decision**: un message direct authentifié est une réponse si son `reply_id` est égal au
  `packet_id` d'un morceau de la file mesh qui remplit trois conditions :
  - `dest` = le nœud émetteur, `origin = 'sms'` et `state = 'sent'` ;
  - `sent_at` ≥ maintenant − `mesh.reply_window` ;
  - n'importe quel morceau `k/n` du même lot désigne le même SMS.

  Le SMS d'origine est `inbox_id`. Le destinataire est le contact dont le numéro est
  **aujourd'hui** celui de `inbox.number` (index unique `contact_number`, 026). Cela donne :
  - aucun contact : refus « contact introuvable » ;
  - pas de droit au direct (direct ou hérité, `meshAllowed(…, 'direct')`) : refus ;
  - contact désinscrit (`sms_opt_out`) : refus « contact désinscrit (STOP) » (FR-004 étendu, pour
    rester cohérent avec les autres envois, qui ne passent jamais outre un STOP sans option
    explicite).
- **Rationale**: aucune table de lien en plus. La ligne `mesh_message` du transfert **est** le
  lien (FR-014), car elle porte le nœud, l'identifiant de paquet final et le SMS d'origine.
  Résoudre le contact au moment de la réponse bloque l'envoi vers un ancien numéro ou un contact
  supprimé (principe III).
- **Rétention**: les morceaux directs `sent` sont gardés au moins `max(retention,
  mesh.reply_window)`. La purge de la 025 est adaptée pour ne pas couper la fenêtre si
  `retention` est plus court.
- **Alternatives considered**: table `mesh_link` dédiée (duplique `mesh_message`) ; résoudre le
  contact au transfert (suivrait un numéro périmé).

## R6 — SMS nés du mesh

- **Decision**: la réponse acceptée est mise dans la file SMS existante, dans la même
  transaction que l'enregistrement du message reçu :
  - même chemin que `bsms send` vers un contact : encodage, segments (3 au plus), échéance de
    24 h, priorité normale ;
  - colonne `sms.mesh_rx_id` → `mesh_rx.id` pour l'origine ;
  - puis événement `sms_enqueued` (existant) et `mesh_reply_queued`.

  La boucle de file de `serve` l'envoie aussitôt (principe VI). Un texte de plus de 3 segments
  est refusé (« texte trop long pour un SMS »). Un message mesh fait au plus 233 octets, donc
  2 segments UCS-2 au pire : ce cas n'arrive pas en pratique, mais il est testé.
- **Rationale**: FR-008 et principe VI. Les états, relances et résultats inconnus de la file SMS
  s'appliquent tels quels (principe III).
- **Alternatives considered**: envoi direct hors file (perd la résistance aux coupures
  Bluetooth) ; une file à part (dupliquerait la logique d'envoi).

## R7 — Doublons et messages de bsms

- **Decision**:
  - table `mesh_rx` avec `UNIQUE (node, packet_id)` : un `INSERT` en conflit est un doublon,
    journalisé (`mesh_rx_duplicate`, info) sans accusé ni SMS (FR-009) ;
  - les paquets `from` = nœud de bsms sont ignorés (FR-010) ;
  - un accusé de bsms n'est jamais une réponse, car il est émis **par** le nœud de bsms.
- **Rationale**: le firmware réémet un message direct tant qu'il n'a pas d'accusé, et MQTT peut
  livrer deux fois. La contrainte unique tient même après un redémarrage (SC-004).

## R8 — Plafonds et coupures

- **Decision**:
  - **Plafond horaire** (`mesh.reply_rate`, 10, de 1 à 60) : nombre de SMS avec
    `mesh_rx_id IS NOT NULL` et `enqueued_at` dans l'heure glissante. Au-delà, refus ; l'événement
    `mesh_rx_refused` (cause « plafond horaire ») est au niveau avertissement la première fois
    d'un blocage, puis au niveau info (même mécanique que `mesh_rate` de la 025).
  - **Plafond journalier** (`mesh.reply_daily`, 20, de 1 à 200) : même compte sur 24 h. Au-delà,
    refus, puis `meshRepliesOff(tx, "plafond du jour", nil)` :
    - `mesh.replies = false` ;
    - `mesh.replies_cause = daily` ;
    - `mesh.replies_at` = maintenant ;
    - événement `mesh_replies_off` au niveau erreur.
  - **`mesh:stop`** : dans `meshRoute`, avant l'analyse du canal, un texte égal à `mesh:stop`
    (casse et espaces ignorés) déclenche la coupure. Si l'expéditeur est un contact autorisé au
    direct : `mesh.replies_cause = stop`, `mesh.replies_by` = l'id du contact, événement
    `mesh_replies_off` (erreur) avec `inbox_id` = ce SMS. Sinon : `mesh_stop_refused`
    (avertissement). Il ne produit jamais de message mesh.
  - **Écart à la spec (FR-011b)** : l'événement **ne contient pas le nom** du contact, car le
    journal ne doit contenir aucun contact (principe II). Il référence le SMS reçu (`inbox_id`).
    `bsms mesh status`, résultat demandé par l'utilisateur, affiche le nom.
- **Rationale**: compter dans la file SMS elle-même, plutôt que dans un compteur à part : pas de
  dérive, et le compte survit au redémarrage.

## R9 — Accusés (réactions et textes)

- **Decision**: les accusés sont des lignes de `mesh_message` avec `origin = 'ack'`, `dest` = le
  nœud, `reply_to` = le `packet_id` du message de l'utilisateur, `emoji` = 1 pour une réaction.
  - ⏳ mis en file dans la transaction qui met le SMS en file.
  - ✅ / ❌ : à chaque tour, `meshLink` compare l'état des SMS nés du mesh à `mesh_rx.ack`
    (`queued` → `done`) : un SMS `sent` donne ✅, un SMS `rejected`, `unknown`, `expired` ou
    `cancelled` donne ❌. Un état intermédiaire (`pending`, `sending`) ne donne rien.
  - Texte de refus : `bsms : <cause>` (≤ 233 octets), avec `reply_id`, sans emoji.
  - Ordre : dans la passe, `ORDER BY origin = 'ack' DESC, id`. Les accusés ne comptent pas dans
    `mesh.rate` (le compte de la 025 filtre `origin IN ('send', 'sms')`), mais l'espacement
    s'applique. Leur échéance est `mesh.ttl`, comme les autres morceaux.
- **Rationale**: réutilise la passe, l'espacement, le résultat inconnu et le journal de la 025.
  La colonne `mesh_rx.ack` évite d'envoyer deux ✅.
- **Affichage dans l'appli Android**: les réactions (`emoji` = 1 + `reply_id`) et l'accusé radio
  sont le format natif de l'appli (tapback). Le rendu réel à travers le pont MQTT du banc est
  vérifié par le test de bout en bout manuel (quickstart, étape 5).

## R10 — Réglages et état

- **Decision**: nouveaux réglages dans `setting`.

  | Réglage | Valeurs | Défaut | Modifiable par `config set` |
  |---|---|---|---|
  | `mesh.reply_window` | durée de 1h à 72h | 24h | oui |
  | `mesh.reply_rate` | 1 à 60 | 10 | oui |
  | `mesh.reply_daily` | 1 à 200 | 20 | oui |
  | `mesh.replies` | `true` / `false` | `false` | non (état, comme `mesh.enabled`) |
  | `mesh.replies_cause` | `manual`, `deadline`, `daily`, `stop` | vide | non |
  | `mesh.replies_by` | id de contact (cause `stop`) | vide | non |
  | `mesh.replies_at` | horodatage de la dernière coupure | vide | non |

  Transitions :
  - `mesh on --replies` : `replies = true`, la cause est effacée ;
  - `mesh on` : `replies = false`, cause `manual` si les réponses étaient actives ;
  - `mesh off` et l'échéance (`meshDisable`) : `replies = false`, cause `manual` ou `deadline`.
- **Rationale**: même modèle que `mesh.enabled`, `mesh.since` et `mesh.until` (025).
  L'historique des coupures est dans le journal ; le réglage ne garde que la dernière.

## R11 — Nœuds connus et confiance

- **Decision**:
  - Table `mesh_node` : copie des `node_info` du nœud (numéro, noms, clé, vue le), rafraîchie à
    chaque session et par les NodeInfo reçues pendant `meshLink`. C'est l'équivalent de
    `mesh_channel` pour les nœuds.
  - `bsms mesh trust !id` lit la copie, après l'avoir rafraîchie par une session si le verrou
    est libre. Si `serve` tient la connexion, la copie est à jour.
  - Table `mesh_trust` : numéro, nom au moment de la déclaration, clé (32 octets), date.
  - **Empreinte affichée** : la clé en base64 (44 caractères), comme l'appli l'affiche dans le
    détail du nœud. `mesh status` en montre les 8 premiers caractères.
  - Clé de `mesh_node` ≠ clé retenue : `mesh status` affiche « clé changée, refaire `bsms mesh
    trust` », et ses messages sont refusés (R2).
- **Rationale**: FR-005. La clé n'est pas un secret, c'est la clé **publique** ; la garder en
  base est sans risque.
- **Alternatives considered**: demander la clé à l'utilisateur (copie de 44 caractères
  fastidieuse et source d'erreurs) ; la lire depuis chaque paquet reçu (ce serait de la confiance
  au premier message, moins explicite).

## R12 — Routage des SMS `mesh:`

- **Decision**: ordre dans `meshRoute`.
  1. `mesh:stop` exact → R8.
  2. Le canal est vide (`mesh: texte`) ou vaut `direct` (`mesh:direct texte`) → transfert en
     direct : droit `direct` requis, au moins un nœud de confiance, une copie par nœud de confiance
     (`origin = 'sms'`, `dest` = le nœud, `channel = 'direct'`).
  3. `stop` suivi d'un texte → refus « nom réservé ».
  4. Sinon → canal, comme en 025.

  `mesh allow … direct` accepte le nom réservé `direct`, et refuse `stop`. Un canal du nœud nommé
  `direct` ou `stop` est marqué « réservé » dans `mesh status` et ne peut pas être visé.
- **Rationale**: FR-006, FR-011b et cas limites. `mesh:direct` est l'alias naturel du droit du
  même nom, et ne coûte rien.

## R13 — Constitution 1.5.0

- **Decision**: amendement MINOR du principe I, dans un commit dédié :
  - la connexion sortante au nœud MAY rester ouverte **en permanence pendant `bsms serve`**,
    quand des nœuds de confiance sont déclarés, pour recevoir leurs messages directs ;
  - toujours vers le seul nœud de `mesh.node`, jamais d'écoute, jamais de clé de canal ;
  - les messages reçus du mesh ne produisent un SMS que sous les garanties du principe III.
- **Rationale**: le principe I actuel dit « seulement le temps d'un échange ». La réception
  exige une connexion durable (R4). Le choix a été fait par le mainteneur au specify
  (connexion A).

## R14 — Démo et faux nœud

- **Decision**:
  - `simNode` gagne :
    - une NodeDB (le nœud de confiance simulé `!00de0001` « Poche (démo) », avec une clé fixe
      de test) ;
    - une méthode `inject(packet)` pour les tests (DM, canal, clé fausse, `pki_encrypted` faux,
      doublon) ;
    - l'enregistrement des paquets émis (DM, réactions) ;
    - le mode `KickOnConnect` (un second client ferme le premier).
  - En démo, le nœud simulé répond à un transfert direct sur deux, après 5 à 20 s, avec une
    phrase tirée d'une liste. Rien ne part vers un vrai nœud ni un vrai téléphone (le téléphone
    de démo est déjà simulé).
- **Rationale**: FR-017, FR-018, principe IV.

## R15 — Banc sans matériel : conditions pour la 027

- **Constats** (sondes du 2027-01-02) :
  1. Avec `meshtasticd -s`, le firmware **n'utilise jamais le chiffrement par clé publique en
     envoi** (`Router.cpp` : `!portduino_config.force_simradio`). Les messages directs partent
     chiffrés par canal et le nœud destinataire les rejette (« Rejecting legacy DM »).
  2. Sans `-s`, avec un fichier de config `Lora: Module: sim`, le nœud reste simulé (radio
     factice, pont MQTT) **et** chiffre par clé publique. Vérifié avec mesh-c et mesh-d.
  3. Les nœuds s'abonnent à `msh/EU_868/2/e/PKI/+` : les messages directs chiffrés par clé
     publique traversent le broker.
  4. `lora.ignore_mqtt` était resté à `true` sur mesh-a (il faut le régler seul ; groupé avec
     d'autres `--set`, il n'a pas été appliqué). Dans ce cas, tout ce qui arrive par MQTT est
     jeté (« Msg came in via MQTT »). C'était sans effet pour la 025, qui émettait seulement
     depuis A ; c'est bloquant pour la 027.
  5. Les nœuds n'apprennent la clé l'un de l'autre qu'après un échange de NodeInfo (diffusion
     toutes les 3 h, ou demande explicite).
- **Decision**:
  - `docs/mesh-banc.md` est mis à jour :
    - conteneurs lancés avec `-c /etc/meshtasticd/config.yaml` (`Lora: Module: sim`) au lieu de
      `-s` ;
    - `ignore_mqtt` réglé seul, puis vérifié ;
    - échange de NodeInfo forcé ;
    - piège « legacy DM » ajouté au tableau.
  - mesh-a et mesh-b sont recréés ainsi avant le test de bout en bout. Leurs clés changent,
    donc l'appli doit réapprendre le nœud B.
