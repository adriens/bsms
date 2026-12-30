# Data Model: Carnet d'adresses et groupes

Migration 2 de `bsms.db` (voir [research.md](./research.md) R1, R3, R11). Les tables de la
002 (`schema_version`, `queue`, `sms`) sont conservées ; instants en UTC au format fixe de
la 002 (tri lexical = tri chronologique).

## contact (Contact)

| Champ | Type | Règle |
|-------|------|-------|
| id | INTEGER PRIMARY KEY | identifiant interne stable, jamais affiché |
| alias | TEXT NOT NULL | tel que saisi ; `^\p{L}[\p{L}\p{N}._-]{0,31}$` (FR-003) |
| key | TEXT NOT NULL UNIQUE | `lower(alias)` Unicode ; unicité insensible à la casse (FR-002) ; absente de `contact_group.key` (trigger) |
| name | TEXT | nom d'affichage facultatif, 1..100 caractères, sans saut de ligne |
| number | TEXT NOT NULL | normalisé : `normalizeNumber` puis indicatif (R3) |
| note | TEXT | facultative, 0..500 caractères |
| created_at | TEXT NOT NULL | |
| updated_at | TEXT NOT NULL | mis à jour à chaque modification |

Index : `UNIQUE(key)` ; `number` (recherche, doublons d'import).

## contact_group (Groupe)

| Champ | Type | Règle |
|-------|------|-------|
| id | INTEGER PRIMARY KEY | |
| name | TEXT NOT NULL | mêmes règles qu'un alias (FR-014) |
| key | TEXT NOT NULL UNIQUE | `lower(name)` ; absente de `contact.key` (trigger) |
| description | TEXT | facultative, 0..200 caractères |
| created_at | TEXT NOT NULL | |
| updated_at | TEXT NOT NULL | |

## group_member (Appartenance)

| Champ | Type | Règle |
|-------|------|-------|
| group_id | INTEGER NOT NULL REFERENCES contact_group(id) ON DELETE CASCADE | |
| contact_id | INTEGER NOT NULL REFERENCES contact(id) ON DELETE CASCADE | supprimer un contact le retire de ses groupes (story 4, sc. 7) |

Clé primaire `(group_id, contact_id)` ; index `(contact_id)`. Pas de groupe dans un groupe.

## setting (Réglage)

| Champ | Type | Règle |
|-------|------|-------|
| name | TEXT PRIMARY KEY | connu de bsms : `country` seulement pour l'instant |
| value | TEXT NOT NULL | `country` : `^\+[1-9][0-9]{0,2}$` |

## sms (existant, colonnes ajoutées)

| Champ | Type | Règle |
|-------|------|-------|
| alias | TEXT | alias du contact au moment de la mise en file ; NULL pour un numéro littéral |
| group_name | TEXT | nom du groupe au moment de la mise en file ; NULL hors envoi à un groupe |

Valeurs figées (FR-007, FR-009) : ni clé étrangère ni mise à jour quand le contact ou le groupe
change ; `replay` recopie `alias` et `group_name`.

## Triggers d'espace de noms

- `contact_key_free` : `BEFORE INSERT ON contact` et `BEFORE UPDATE OF key ON contact` →
  `RAISE(ABORT, 'alias déjà utilisé par un groupe')` si `NEW.key` existe dans `contact_group`.
- `group_key_free` : symétrique sur `contact_group`.

## Règles de validation (Go, avant écriture)

| Règle | Source | Erreur |
|-------|--------|--------|
| alias / nom de groupe conforme | FR-003, FR-014 | code 2, rappel de la règle |
| alias libre (contact et groupe) | FR-002, FR-014 | code 2, « alias déjà utilisé : michele (contact) » |
| numéro valide puis normalisé | FR-002, FR-021 | code 2 |
| indicatif conforme | FR-021 | code 2 |
| membre de groupe existant | FR-014 | code 2, alias inconnu + suggestions |
| groupe non vide à l'envoi | FR-015 | code 2 |

## Résolution d'un destinataire (non stocké)

`Recipient{alias, name, number}` ; `send` reçoit une liste :

- numéro littéral → 1 destinataire sans alias ;
- alias de contact → 1 destinataire ;
- nom de groupe → membres triés par alias, dédoublonnés par numéro ; `group` renseigné.

## Transitions

Pas d'états nouveaux : les SMS créés par alias ou groupe suivent les états de la 002.
