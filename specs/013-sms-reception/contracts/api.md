# Contrat API locale : SMS reçus (013)

Même serveur, même boucle locale, même authentification Basic que `/messages` (FR-012).
Ajouts dans `openapi.json`. Les appels API ne marquent jamais un SMS comme lu.

## `GET /inbox`

Paramètres : `from` (alias, groupe ou numéro ; répétable), `since`, `until` (RFC 3339),
`unread` (`true`), `stop` (`true`), `limit` (1–100, défaut 50), `offset` (≥ 0).
Erreurs : 400 paramètre invalide (format d'erreur existant), 401 sans identifiants.

```json
{
  "sms": [
    {
      "id": 7,
      "received_at": "2027-01-01T09:12:00+11:00",
      "fetched_at": "2027-01-01T09:12:41+11:00",
      "from": {
        "sender": "+687000012",
        "number": "+687000012",
        "contact": {"alias": "marie", "name": "Marie Exemple", "client_id": "CRM-0001"},
        "ambiguous": []
      },
      "text": "Oui, à demain !",
      "read": false,
      "stop_request": false,
      "stop_applied_at": null
    }
  ],
  "total": 1,
  "unread": 1
}
```

- `from.number` null pour un expéditeur alphanumérique ; `from.contact` null si inconnu ou
  ambigu ; `from.ambiguous` liste les alias quand il y en a plusieurs.
- En démo, la réponse porte `"simulation": true` comme les autres réponses de démo.

## `GET /inbox/{id}`

Le même objet SMS ; 404 `{"code":404,"message":"SMS reçu introuvable"}`.

## `/health`

Ajout : `"inbox": {"enabled": true, "last_fetch": "…", "last_error": null}` (sans contenu).
