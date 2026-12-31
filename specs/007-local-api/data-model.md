# Data Model: API locale d'envoi de SMS

## Migration 3 (versionnée, sans perte)

```sql
CREATE TABLE api_message (
	id         TEXT PRIMARY KEY,          -- fourni par le client ou généré (R5)
	queue      TEXT NOT NULL REFERENCES queue(name),
	created_at TEXT NOT NULL
);
ALTER TABLE sms ADD COLUMN message_id TEXT REFERENCES api_message(id) ON DELETE SET NULL;
CREATE INDEX sms_message ON sms (message_id);
```

- Les SMS existants et ceux de la CLI ont `message_id = NULL`.
- `purge` (rétention) et `queue purge`/`queue delete` suppriment aussi les `api_message` qui
  n'ont plus aucun SMS.

## Message API

| Champ | Source | Règle |
|-------|--------|-------|
| id | `id` ou généré | 1–36 `[A-Za-z0-9_-]`, unique → sinon 409 |
| texte | `textMessage.text` / `message` | normalisé, non vide, ≤ 3 SMS |
| destinataires | `phoneNumbers` | 1–100, chacun numéro, alias ou groupe ; dédoublonnés |
| priorité | `priority` | R9 |
| échéance | `ttl` / `validUntil` | R9, défaut 24 h |
| SMS | `sms.message_id` | un par numéro résolu |

État dérivé des SMS (R8) ; jamais stocké.

## SMS en file

Inchangé, plus `message_id`. Le `group_name` figé est celui du groupe d'origine de chaque
destinataire (une requête peut mêler numéros, alias et groupes).

## Réglages

| Nom | Défaut | Validation |
|-----|--------|------------|
| `api.user` | `bsms` | 1–64 caractères, sans `:` |
| `api.password` | généré au premier `serve` | ≥ 12 caractères ; masqué dans `config list` |

## Instance `serve`

Fichier `<base>.serve.lock` (0600) : verrou exclusif + JSON `{"port":…, "poll":true}` (aucun pid : R7).
Libre = pas de `serve`.
