# Data Model: Réception des SMS (013)

Migration 5 (versionnée, sans perte : seulement des créations).

## Table `inbox` — SMS reçu

| Colonne | Type | Règle |
|---------|------|-------|
| `id` | INTEGER PK | identifiant local stable, croissant |
| `sender` | TEXT NOT NULL | expéditeur tel que reçu (numéro ou nom alphanumérique) |
| `number` | TEXT NULL | numéro normalisé (même règle que l'envoi), NULL si non numérique (R7) |
| `received_at` | TEXT NOT NULL | date du téléphone, interprétée heure locale, stockée UTC (R3) |
| `fetched_at` | TEXT NOT NULL | date d'enregistrement par bsms |
| `text` | TEXT NOT NULL | texte exact (bMessage, R2) |
| `fingerprint` | TEXT NOT NULL UNIQUE | `sha256(sender \| received_at \| text)` (R4) |
| `stop_request` | INTEGER NOT NULL 0/1 | mot-clé de désinscription (R8) |
| `stop_applied_at` | TEXT NULL | date d'application par `inbox stop` |
| `read_at` | TEXT NULL | NULL = non lu (local, R10) |

Index : `received_at DESC`, `number`, `read_at`.

## Table `inbox_seen` — poignées MAP déjà traitées

| Colonne | Type | Règle |
|---------|------|-------|
| `device` | TEXT | adresse Bluetooth du téléphone |
| `handle` | TEXT | poignée MAP (chaîne, 64 bits) |
| `received_at` | TEXT | pour l'élagage (R5) |
| `inbox_id` | INTEGER NULL | SMS correspondant (NULL si ignoré : MMS, vide ; ou effacé) |

PK (`device`, `handle`). Pas de clé étrangère stricte : `inbox purge` efface `inbox` mais garde
`inbox_seen` (R5) ; `inbox_id` passe à NULL.

## Réglages (table `setting` existante)

| Nom | Défaut | Validation |
|-----|--------|------------|
| `inbox.enabled` | absent = désactivé | `true`/`false` (ParseBool) ; false → true pose `inbox.since` |
| `inbox.interval` | 60 s | durée de 10 s à 1 h |
| `inbox.retention` | 30 j | même format que `retention` ; 0 = illimité |
| `inbox.since` | — | interne (pas dans `config list`), date RFC 3339 de l'activation |

## Relève (non stockée)

Résultat en mémoire et dans le journal : `{started, phone, seen, new, skipped, restored_unread,
stopped_early, error}` — jamais de numéro ni de texte (FR-017).

## Expéditeur affiché (calculé)

`sender` → si `number` NULL : brut ; sinon contacts dont `contact.number = inbox.number` :
0 → numéro ; 1 → alias, nom, identifiant client ; ≥ 2 → `ambiguous` + liste des alias.

## Transitions

- **Lu** : non lu → lu (`inbox show`, détail console) ; jamais l'inverse.
- **STOP** : `stop_request=1` → `inbox stop <id>` → contact unique : `sms_opt_out=1`,
  `sms_opt_out_at=received_at` (sauf déjà refusant : rien), `stop_applied_at=now` ; inconnu ou
  ambigu : refus, code 1.
- **Effacement** : conservation (`received_at` < now − `inbox.retention`, sauf R9) ;
  `inbox purge [--before <date>|--older-than <durée>] [--force]`.
