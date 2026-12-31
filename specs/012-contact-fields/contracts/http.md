# Contrat HTTP : refus des SMS dans l'API locale

Seul `POST /messages` (et son alias `/message`) change ; les autres routes sont inchangées,
hormis le motif d'annulation visible dans `GET /messages/{id}`.

## Requête

Champ facultatif ajouté (extension bsms, ignoré par les autres implémentations) :

| Champ | Type | Défaut | Rôle |
|---|---|---|---|
| `ignoreOptOut` | booléen | `false` | passe outre le refus des SMS pour tous les destinataires de la requête |

## Réponses

- Un destinataire (numéro ou alias) en refus, sans `ignoreOptOut` → **400**, comme une entrée
  invalide (research R11 de 007) ; rien n'est mis en file :

  ```json
  {"message": "destinataire en refus des SMS : jeanne", "data": {"phoneNumber": "jeanne"}}
  ```
  Le message cite l'entrée telle qu'envoyée par le client, jamais un nom du carnet.
- Un groupe : les membres en refus sont exclus ; les autres sont mis en file ; tous exclus → 400.
- `GET /messages/{id}` : un SMS annulé avant envoi pour refus apparaît avec l'état `Failed` ou
  `Cancelled` selon la règle existante, et `error` « refus des SMS du destinataire ».

`openapi.json` décrit `ignoreOptOut` et le nouveau cas 400.
