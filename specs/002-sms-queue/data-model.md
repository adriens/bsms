# Data Model: File d'attente de SMS

Base SQLite `bsms.db` (voir [research.md](./research.md) R1, R11). Instants stockés en UTC,
texte RFC 3339 nanosecondes (tri lexical = tri chronologique).

## schema_version

| Champ | Type | Règle |
|-------|------|-------|
| version | INTEGER NOT NULL | une seule ligne ; numéro de la dernière migration appliquée |

## queue (File)

| Champ | Type | Règle |
|-------|------|-------|
| name | TEXT PRIMARY KEY | `default` créée par la migration 1 ; seule file utilisée (FR-016) |
| created_at | TEXT NOT NULL | |

## sms (SMS en file)

| Champ | Type | Règle |
|-------|------|-------|
| id | INTEGER PRIMARY KEY AUTOINCREMENT | identifiant stable, jamais réutilisé, affiché `#id` |
| queue | TEXT NOT NULL REFERENCES queue(name) | `default` |
| number | TEXT NOT NULL | normalisé (`normalizeNumber`), comme `send` |
| text | TEXT NOT NULL | normalisé (`normalizeText`) |
| encoding | TEXT NOT NULL | `gsm7` \| `ucs2` |
| segments | INTEGER NOT NULL | 1..3 (`maxSegments`) |
| priority | INTEGER NOT NULL | 0 `low` (défaut), 1 `high`, 2 `urgent` |
| state | TEXT NOT NULL | voir transitions |
| enqueued_at | TEXT NOT NULL | instant de mise en file |
| deadline | TEXT NOT NULL | échéance absolue (TTL), > `enqueued_at` |
| attempts | INTEGER NOT NULL DEFAULT 0 | échecs de connexion + transfert éventuel |
| last_error | TEXT | dernière cause, sans numéro ni texte |
| device | TEXT | adresse du téléphone utilisé (au transfert) |
| finished_at | TEXT | instant du passage à un état final |
| replay_of | INTEGER REFERENCES sms(id) | SMS d'origine si c'est un rejeu |
| replayed_as | INTEGER REFERENCES sms(id) | dernier rejeu créé depuis ce SMS |

Index : `(queue, state, priority DESC, enqueued_at, id)` pour l'ordre d'envoi ;
`(state, finished_at)` pour l'historique, la DLQ et la purge.

### Validation

- Numéro, texte, limite de 3 SMS : mêmes règles que `send` (FR-003) → sinon code 2.
- `--ttl` : durée > 0 ou date future → sinon code 2 (FR-004).
- `--priority` : `low` | `high` | `urgent` → sinon code 2.

### États et transitions

```text
pending ──réservé──▶ sending ──accepté──▶ sent
   │                    ├──refusé───────▶ rejected
   │                    └──inconnu/coupé─▶ unknown
   ├──échéance passée──▶ expired
   └──annulation──────▶ cancelled
sending (orphelin, processus mort) ──début de passe──▶ unknown
```

- Finals : `sent`, `rejected`, `unknown`, `expired`, `cancelled` ; `finished_at` renseigné.
- `pending` → échec de connexion : reste `pending`, `attempts+1`, `last_error` (SMS en tête
  seulement).
- Annulation et changement de priorité : seulement depuis `pending` (FR-012), sinon code 1.
- Libellés affichés : en attente, en cours, envoyé, rejeté, résultat inconnu, expiré, annulé.

### Vues dérivées

- **Ordre d'envoi** : `state = 'pending' AND deadline > now` trié `priority DESC,
  enqueued_at, id`.
- **Historique** : états finaux, `finished_at DESC`, filtre par état, limite (défaut 20).
- **DLQ** : `state IN ('rejected','unknown','expired')`, `finished_at DESC`, avec `last_error`,
  `attempts`, `replayed_as` ; total par état.

### Rejeu (FR-019)

Depuis un SMS de la DLQ : nouvelle ligne `pending` (même `queue`, `number`, `text`,
`encoding`, `segments` ; `priority` d'origine sauf `--priority` ; nouvelle `deadline` depuis
maintenant), `replay_of` = origine ; l'origine reçoit `replayed_as` = nouvel id, rien d'autre
ne change. Rejouer un SMS déjà rejoué est permis (le dernier rejeu est retenu).

### Purge (FR-017)

À chaque ouverture : suppression des SMS finaux dont `finished_at` < maintenant −
`BSMS_RETENTION` (défaut 30 j). Les `pending`/`sending` ne sont jamais purgés. Les liens
`replay_of`/`replayed_as` vers une ligne purgée sont mis à NULL (`ON DELETE SET NULL`).

### Passe de traitement (bilan, non stocké)

`sent`, `rejected`, `unknown`, `expired`, `pending` (restants) : compteurs de la passe,
affichés à la fin et utilisés pour le code de sortie (research R8).
