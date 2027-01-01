# Contrat API locale : journal d'événements (015)

Même serveur, même boucle locale, même authentification Basic que les autres routes (FR-013).
Ajout dans `openapi.json` (schéma `Event`, `EventPage`). Lecture seule.

## `GET /events`

Paramètres :

| Paramètre | Valeur | Défaut |
|-----------|--------|--------|
| `after` | `seq` ≥ 0 : événements **suivants**, triés croissants | absent : les `limit` plus récents, triés croissants |
| `limit` | 1–1000 | 100 |
| `since`, `until` | RFC 3339 | — |
| `sms` | id d'un SMS envoyé (correspond à `id` ou `ref`) | — |
| `received` | id d'un SMS reçu | — |
| `level` | `info`, `warn`, `error` (niveau minimal) | — |
| `name` | nom d'événement, répétable | — |
| `source` | `cli`, `serve`, `api`, `console`, `demo`, `backfill`, répétable | — |

Erreurs : 400 paramètre invalide (format d'erreur existant, message en français), 401 sans
identifiants.

```json
{
  "events": [
    {
      "seq": 1042,
      "time": "2027-01-01T09:12:00+11:00",
      "source": "cli",
      "event": "cancelled",
      "level": "info",
      "queue": "default",
      "id": 12,
      "priority": "high",
      "state": "cancelled"
    },
    {
      "seq": 1043,
      "time": "2027-01-01T09:12:03+11:00",
      "source": "serve",
      "event": "connect_failed",
      "level": "warn",
      "queue": "default",
      "id": 13,
      "cause": "téléphone injoignable (délai dépassé)",
      "retry_in": "4s"
    }
  ],
  "last_seq": 1043,
  "more": false,
  "missed": false
}
```

- `last_seq` : `seq` du dernier événement **examiné** (même s'il est filtré) ; à repasser comme
  `after` à l'appel suivant. Sans événement nouveau : `last_seq = after`.
- `more` : `true` s'il reste des événements après `last_seq` (page pleine).
- `missed` : `true` si `after < min(seq) - 1` : des événements ont été effacés par la
  conservation ; la réponse contient la suite disponible.
- Chaque page est lue dans un seul instantané : ni trou ni doublon entre deux pages, même si
  des événements sont consignés pendant la lecture.
- Champs absents quand ils sont vides (comme aujourd'hui dans `serve --json`). Jamais de numéro,
  de texte, d'alias ni d'adresse Bluetooth.
- En démo, la réponse porte `"simulation": true`.

## `/health`

Ajout : `"events": {"last_seq": 1043}` (pour qu'un client démarre son suivi au bon endroit).
