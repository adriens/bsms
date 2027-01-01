# Data Model: Répondre par SMS depuis le réseau Meshtastic

Migration 10 (`store.go`), dans une transaction comme les précédentes. Aucun texte de message
hors de `mesh_message.text` et `sms.text`, locaux comme en 025.

## Message mesh (table `mesh_message`, reconstruite)

SQLite ne sait pas modifier un `CHECK`. La table est donc reconstruite : création de
`mesh_message_new`, copie, suppression, renommage, puis recréation des index. Les lignes de la
025 gardent `dest = NULL`.

Colonnes de la 025 inchangées. Changements :

| Colonne | Type | Règle |
|---|---|---|
| `origin` | TEXT NOT NULL | `send`, `sms` **ou `ack`** (accusé, R9) |
| `channel` | TEXT NOT NULL | clé du canal, ou **`direct`** pour un message direct |
| `dest` | INTEGER NULL | **nouveau** : numéro du nœud destinataire d'un message direct ; NULL sur un canal |
| `reply_to` | INTEGER NULL | **nouveau** : `packet_id` du message visé (accusés) |
| `emoji` | INTEGER NOT NULL DEFAULT 0 | **nouveau** : 1 = réaction (le texte est l'emoji) |

Contraintes ajoutées :
- `CHECK ((channel = 'direct') = (dest IS NOT NULL))` ;
- `CHECK (origin <> 'ack' OR (dest IS NOT NULL AND reply_to IS NOT NULL))`.

Index ajoutés :
- `mesh_message_reply ON (dest, packet_id) WHERE dest IS NOT NULL AND origin = 'sms'` : reconnaître
  une réponse (R5) ;
- `mesh_message_ack ON (reply_to) WHERE origin = 'ack'`.

Priorité dans la passe : `ORDER BY (origin = 'ack') DESC, id`. Le débit `mesh.rate` ne compte que
`origin IN ('send', 'sms')`.

Un transfert `mesh:` direct crée un lot (`batch`) **par nœud de confiance**, chacun avec ses
morceaux `k/n`.

### Transitions

Celles de la 025, avec deux ajouts :
- un accusé, comme tout morceau, peut finir `sent`, `unknown`, `expired` ou `refused` ;
- un message direct refusé par le nœud (`PKI_FAILED`, `PKI_SEND_FAIL_PUBLIC_KEY`, ou
  `error_reason` non nul dans un `ROUTING_APP`) passe à `refused`, avec la cause
  « clé du nœud refusée ». Il n'est pas renvoyé.

### Rétention

Les morceaux `origin = 'sms'`, `dest` non NULL, sont gardés au moins `max(retention,
mesh.reply_window)` après `sent_at` (FR-014).

## Nœud connu (table `mesh_node`, nouvelle)

Copie de la NodeDB du nœud de bsms, comme `mesh_channel` pour les canaux.

| Colonne | Type | Règle |
|---|---|---|
| `num` | INTEGER PK | numéro du nœud (affiché `!%08x`) |
| `long_name`, `short_name` | TEXT NOT NULL | tels que le nœud les annonce (peuvent être vides) |
| `public_key` | BLOB NULL | 32 octets, ou NULL (firmware trop ancien) |
| `seen_at` | TEXT NOT NULL | dernière mise à jour (session ou NodeInfo) |

Remplacée en entier à chaque lecture de config, et mise à jour ligne par ligne par les NodeInfo
reçues pendant la connexion permanente. Le nœud de bsms lui-même n'y figure pas.

## Nœud de confiance (table `mesh_trust`, nouvelle)

| Colonne | Type | Règle |
|---|---|---|
| `num` | INTEGER PK | numéro du nœud |
| `name` | TEXT NOT NULL | `long_name` au moment du `trust` |
| `public_key` | BLOB NOT NULL | `CHECK (length(public_key) = 32)` |
| `created_at` | TEXT NOT NULL | |

- Écrite seulement par `bsms mesh trust` et `untrust`, jamais par l'API ni le mesh.
- `trust` sur un nœud déjà déclaré :
  - clé inchangée : rien à faire (code 0) ;
  - clé différente : remplace la clé, après l'affichage de l'ancienne et de la nouvelle empreinte.
- **Clé changée** : un `mesh_node.public_key` différent de celui de `mesh_trust`.

## Message direct reçu (table `mesh_rx`, nouvelle)

Une ligne par message direct authentifiable reçu d'un nœud **de confiance** (paquet texte,
`to` = nœud de bsms). Les messages de nœuds inconnus ne sont pas gardés : ils donnent seulement
un événement.

| Colonne | Type | Règle |
|---|---|---|
| `id` | INTEGER PK | |
| `node` | INTEGER NOT NULL | émetteur (`from`) |
| `packet_id` | INTEGER NOT NULL | `MeshPacket.id` |
| `pki` | INTEGER NOT NULL | 1 si chiffré par clé publique |
| `reply_id` | INTEGER NULL | message visé |
| `received_at` | TEXT NOT NULL | |
| `result` | TEXT NOT NULL | `queued` ou `refused` |
| `cause` | TEXT NULL | cause du refus (≤ 200, sans donnée personnelle) |
| `batch` | INTEGER NULL | lot transféré visé, si reconnu |
| `sms_id` | INTEGER NULL | REFERENCES `sms(id)` ON DELETE SET NULL |
| `ack` | TEXT NOT NULL DEFAULT `none` | `none`, `waiting` (⏳ envoyé), `done` (✅ ou ❌ mis en file) |

- Unicité : `UNIQUE (node, packet_id)`. Un conflit est un doublon (FR-009) : aucune écriture,
  aucun accusé, seulement l'événement `mesh_rx_duplicate`.
- **Pas de colonne texte** : le texte n'existe que dans `sms.text`.
- Effacement : avec la rétention de l'historique.

## SMS né du mesh (table `sms`, existante)

- Colonne ajoutée : `mesh_rx_id INTEGER REFERENCES mesh_rx(id) ON DELETE SET NULL`.
- Index : `sms_mesh ON sms (enqueued_at) WHERE mesh_rx_id IS NOT NULL`, pour les plafonds.
- Mise en file comme `bsms send <contact>` : queue `default`, priorité normale, échéance de 24 h,
  segments ≤ 3, `ignore_opt_out = 0`.

## Plafonds (calculés)

```sql
SELECT
  count(*) FILTER (WHERE enqueued_at > :now_minus_1h)  AS last_hour,
  count(*) FILTER (WHERE enqueued_at > :now_minus_24h) AS last_day
FROM sms WHERE mesh_rx_id IS NOT NULL AND enqueued_at > :now_minus_24h
```

## Reconnaître une réponse (R5)

```sql
SELECT m.batch, m.inbox_id FROM mesh_message m
WHERE m.dest = :node AND m.packet_id = :reply_id
  AND m.origin = 'sms' AND m.state = 'sent' AND m.sent_at > :now_minus_window
```

Puis le contact dont le numéro est `inbox.number` (index unique `contact_number`, 026) :
- il doit avoir le droit `direct`, direct ou hérité (requête des droits effectifs de la 025) ;
- il ne doit pas être désinscrit (`sms_opt_out = 0`).

## Réglages et état (table `setting`, existante)

| Clé | Défaut | Validation | `config set` |
|---|---|---|---|
| `mesh.reply_window` | 24h | durée de 1h à 72h | oui |
| `mesh.reply_rate` | 10 | 1 à 60 SMS par heure glissante | oui |
| `mesh.reply_daily` | 20 | 1 à 200 SMS par 24 h glissantes | oui |
| `mesh.replies` | false | écrit par `mesh on [--replies]`, `off`, l'échéance, le plafond du jour, `mesh:stop` | non |
| `mesh.replies_cause` | — | `manual`, `deadline`, `daily`, `stop` | non |
| `mesh.replies_by` | — | id du contact (cause `stop` seulement) | non |
| `mesh.replies_at` | — | date de la dernière coupure | non |

### Transitions de `mesh.replies`

```text
false ──mesh on --replies──────────────▶ true  (cause, by et at effacés)
true  ──mesh on (sans --replies)───────▶ false, cause manual
true  ──mesh off / échéance────────────▶ false, cause manual / deadline  (événement mesh_disabled)
true  ──plafond du jour dépassé────────▶ false, cause daily  (événement mesh_replies_off)
true  ──SMS mesh:stop autorisé─────────▶ false, cause stop, by = contact  (événement mesh_replies_off)
```

Rien ne fait passer `mesh.replies` à true, sauf `bsms mesh on --replies` lancé en CLI.

## Événements (table `event`, existante)

- Colonne ajoutée : `node TEXT` (`!%08x`), l'identifiant du nœud émetteur ou destinataire.
  C'est l'appareil de l'utilisateur, pas un contact.
- Aucun nom de contact, numéro ni texte (principe II). Le contact se retrouve par `sms_id` ou
  `inbox_id`, dans les commandes interactives.

| Nom | Niveau | Colonnes remplies |
|---|---|---|
| `mesh_rx_queued` | info | `node`, `ref` = `mesh_rx.id`, `sms_id`, `inbox_id` (SMS d'origine) |
| `mesh_rx_refused` | warn (plafond horaire : warn au début d'un blocage, puis info) | `node`, `ref`, `cause` |
| `mesh_rx_rejected` | warn | `node`, `cause` (nœud non autorisé, clé changée, non chiffré) ; aucun accusé |
| `mesh_rx_duplicate` | info | `node`, `ref` |
| `mesh_ack_sent` | info | `node`, `ref` = `mesh_rx.id`, `state` = `queued`, `accepted` ou `failed`, ou `text` pour un refus |
| `mesh_replies_on` | info | — |
| `mesh_replies_off` | error | `cause` (`stop` ou `daily`), `inbox_id` (le SMS `mesh:stop`) |
| `mesh_stop_refused` | warn | `inbox_id`, `cause` (expéditeur inconnu ou sans droit au direct) |
| `mesh_trusted`, `mesh_untrusted` | info | `node` |

Les événements de la 025 (`mesh_enqueued`, `mesh_sent`, etc.) portent `node` pour les messages
directs et `channel` = `direct`.

## Préfixe d'un SMS reçu (R12)

Ordre d'analyse dans `meshRoute` :
1. `^\s*mesh:stop\s*$` (casse ignorée) : coupure ;
2. canal vide ou `direct` : transfert direct ;
3. `stop` suivi d'un texte : refus « nom réservé » ;
4. sinon : canal de la 025.
