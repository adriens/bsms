# Data Model: Transfert des SMS vers un réseau Meshtastic

Migration 9 (store.go), dans une transaction comme les précédentes.

## Message mesh (table `mesh_message`, nouvelle)

Un morceau par ligne ; les morceaux d'un même texte partagent `batch`.

| Colonne | Type | Règle |
|---|---|---|
| `id` | INTEGER PK | ordre d'envoi |
| `batch` | INTEGER NOT NULL | `id` du premier morceau du texte |
| `part`, `parts` | INTEGER NOT NULL | `k/n`, 1 ≤ part ≤ parts ≤ 8 |
| `origin` | TEXT NOT NULL | `send` ou `sms` |
| `inbox_id` | INTEGER NULL | REFERENCES `inbox(id)` ON DELETE SET NULL ; non nul si `origin = sms` à la création |
| `channel` | TEXT NOT NULL | clé du canal (nom en minuscules, `pub`) |
| `text` | TEXT NOT NULL | morceau prêt à émettre (≤ 233 octets UTF-8) ; local, comme `sms.text` |
| `state` | TEXT NOT NULL | voir transitions |
| `created_at`, `deadline` | TEXT NOT NULL | `deadline` = création + `mesh.ttl` |
| `attempts` | INTEGER NOT NULL DEFAULT 0 | sessions où l'envoi a été tenté |
| `packet_id` | INTEGER NULL | `MeshPacket.id` du dernier essai |
| `sent_at` | TEXT NULL | remise au nœud |
| `cause` | TEXT NULL | ≤ 200 caractères, sans donnée personnelle |

Index : `(state, id)`, `(sent_at)` pour le débit horaire.
Effacement : avec la rétention de l'historique (`retention`), comme les SMS terminés.

### Transitions

```text
pending ──session, écriture──▶ sending ──queueStatus res=0──▶ sent
   │                              ├──queueStatus res≠0──▶ pending (nouvel essai)
   │                              └──coupure/délai──────▶ unknown (jamais renvoyé)
   ├──échéance passée──────────▶ expired
   ├──canal absent du nœud─────▶ refused
   └──mesh off (origin = sms)──▶ cancelled
sending au démarrage de serve ou d'une passe ─▶ unknown
```

## Canal connu (table `mesh_channel`, nouvelle)

| Colonne | Type | Règle |
|---|---|---|
| `idx` | INTEGER PK | 0 à 7 |
| `name` | TEXT NOT NULL | nom du nœud, peut être vide pour le principal |
| `key` | TEXT NOT NULL UNIQUE | minuscules ; `pub` pour le rôle principal |
| `role` | TEXT NOT NULL | `primary` ou `secondary` (les désactivés ne sont pas gardés) |
| `seen_at` | TEXT NOT NULL | date de la session qui l'a lu |

Remplacée en entier à chaque session. Jamais de clé (PSK) : FR-016. Simple copie : le nœud fait
foi.

## Droit mesh (table `mesh_right`, nouvelle)

| Colonne | Type | Règle |
|---|---|---|
| `id` | INTEGER PK | |
| `contact_id` | INTEGER NULL | REFERENCES `contact(id)` ON DELETE CASCADE |
| `group_id` | INTEGER NULL | REFERENCES `contact_group(id)` ON DELETE CASCADE |
| `channel` | TEXT NOT NULL | clé du canal |
| `created_at` | TEXT NOT NULL | |

- CHECK : exactement un de `contact_id`, `group_id`.
- Unicité : index uniques partiels `(contact_id, channel) WHERE contact_id IS NOT NULL` et
  `(group_id, channel) WHERE group_id IS NOT NULL`.
- Un droit sur un canal absent du nœud est gardé (le canal peut revenir) et signalé.

### Droits effectifs d'un contact

```sql
SELECT channel FROM mesh_right WHERE contact_id = :c
UNION
SELECT r.channel FROM mesh_right r JOIN group_member m ON m.group_id = r.group_id
WHERE m.contact_id = :c
```

## État et réglages (table `setting`, existante)

| Clé | Défaut | Validation |
|---|---|---|
| `mesh.node` | — | `/chemin` (série) ou `hôte[:port]` (TCP, 4403) |
| `mesh.channel` | — | nom de canal ; `pub` refusé comme défaut implicite du transfert |
| `mesh.max_parts` | 3 | 1 à 8 |
| `mesh.rate` | 20 | morceaux par heure glissante, 1 à 120 |
| `mesh.spacing` | 10s | 2s à 10m |
| `mesh.ttl` | 6h | 1m à 7d |
| `mesh.enabled` | false | écrit par `mesh on/off` |
| `mesh.since` | — | date d'activation, écrite par `mesh on` |
| `mesh.until` | — | échéance optionnelle, écrite par `mesh on --until` |

`mesh.enabled`, `mesh.since`, `mesh.until` ne sont pas modifiables par `bsms config set` (comme
les autres états internes) ; `mesh on/off` les écrit et journalise.

## Événement (table `event`, existante)

- Colonne ajoutée : `channel TEXT` (clé du canal), migration 9.
- Famille `mesh_*` (research R13) : `ref` = id du message mesh (`batch`), `inbox_id` pour un
  SMS reçu, `count` = morceaux, `cause` pour les refus. Aucun nom, numéro ni texte.

## Préfixe d'un SMS reçu

`^\s*mesh:(\S*)\s*(.*)$`, casse ignorée, sur tout le texte (`(?s)`). Groupe 1 = canal (vide →
refus « canal manquant »), groupe 2 = texte (vide → refus « texte vide »).

## Message transféré

`<contact.label()> : <texte>` ; découpage et troncature : research R9.
