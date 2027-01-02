# Data Model: Historique SMS du téléphone (migration 14)

## PhoneSent (`phone_sent`, nouvelle table)

SMS envoyé depuis le téléphone, toujours terminé, jamais dans une file.

| Champ | Type | Règles |
|---|---|---|
| `id` | INTEGER PK | |
| `device` | TEXT NOT NULL | appareil d'où il a été relevé |
| `number` | TEXT NOT NULL | destinataire normalisé (`country`). Correspondant alphanumérique ou code court gardé tel quel |
| `text` | TEXT NOT NULL | non vide, entier, sans limite de parties |
| `encoding` | TEXT NOT NULL | `gsm7` ou `ucs2`, calculé |
| `segments` | INTEGER NOT NULL | ≥ 1, calculé, pour information |
| `sent_at` | TEXT NOT NULL | date réelle d'envoi sur le téléphone (UTC) |
| `taken_at` | TEXT NOT NULL | date de prise en charge par bsms (UTC), ≥ `sent_at` en pratique |
| `imported` | INTEGER NOT NULL DEFAULT 0 | 1 = import, 0 = relève de `serve` |

Index : `(sent_at)` et `(number, sent_at)`.

## PhoneSeen (`phone_seen`, nouvelle table)

Trace du dossier « envoyés » : une poignée et un destinataire ne sont traités qu'une fois.

| Champ | Type | Règles |
|---|---|---|
| `device` | TEXT NOT NULL | |
| `handle` | TEXT NOT NULL | poignée MAP |
| `number` | TEXT NOT NULL | destinataire (un envoi multiple donne plusieurs lignes) |
| `sent_at` | TEXT NOT NULL | sert de plancher au rattrapage |
| `phone_sent_id` | INTEGER NULL → `phone_sent(id)` ON DELETE SET NULL | rangé comme SMS du téléphone |
| `sms_id` | INTEGER NULL UNIQUE → `sms(id)` ON DELETE SET NULL | rapproché d'un SMS bsms, au plus une fois |

PK `(device, handle, number)`. Les deux références NULL signifient « ignoré » (MMS, texte vide).

## Inbox (`inbox`, existante)

- Nouveau champ `imported INTEGER NOT NULL DEFAULT 0`.
- Règle d'import : `imported = 1`, `read_at` = heure de l'import, `stop_applied_at` NULL même si
  `stop_request = 1`.

## Vues et déclencheurs recréés

- `fact_message` :
  - branche `phone_sent` : `message_key = 'ph-'||id`, `direction = 'out'`, `state = 'sent'`,
    `origin = 'phone'` ;
  - nouvelles colonnes `sender` (`bsms` / `phone` / NULL), `taken_utc` et `imported`.
- `dim_correspondent` : union avec les numéros de `phone_sent`.
- `agg_message_minute` : branche `phone_sent` avec `origin = 'phone'`.
- `inbox_received_total` : ne compte plus les importés (`WHEN NEW.imported = 0`).
- `phone_sent_total` : `bsms.phone.sent` +1 à chaque insertion avec `imported = 0`.

## Import (exécution, non stockée)

Compteurs : `received`, `sent`, `matched`, `skipped`, `batches`. Liste des STOP trouvés
(numéro, date). Seuls les compteurs vont dans l'événement `history_imported`.

## Rapprochement (règle)

Un SMS du dossier « envoyés » est rapproché du SMS `sms` qui remplit toutes ces conditions :
- même numéro normalisé et même texte ;
- état `sent` ou `unknown` ;
- `finished_at` à 10 minutes ou moins de l'envoi ;
- pas encore présent dans `phone_seen.sms_id`.

S'il y en a plusieurs, le plus proche en date est retenu.
