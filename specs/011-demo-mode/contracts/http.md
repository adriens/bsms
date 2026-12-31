# Contract: HTTP du mode démo

Toutes les routes de `serve` (contrat 007 et 010) existent à l'identique, avec les identifiants
`demo` / `demo`. Seules différences :

## `GET /health`

Champ ajouté au premier niveau, présent seulement en démo :

```json
{"status": "pass", "version": "0.16.0", "simulation": true,
 "checks": {"queue:pending": {"status": "pass", "observedValue": 3},
            "poll": {"status": "pass", "description": "envoi simulé : aucun SMS réel"}}}
```

`serve` n'émet pas le champ `simulation` (réponse inchangée).

## Pages HTML (`/`, `/dashboard`, 404)

- Bandeau permanent en haut de chaque page : « SIMULATION — aucun SMS n'est envoyé ; données
  fictives », couleur distincte, rendu côté serveur (visible sans JavaScript).
- Titre de l'onglet du navigateur préfixé « [démo] ».
- Le bandeau est aussi présent dans les fragments rafraîchis (`?part=status`,
  `/dashboard/live`) qui remplacent l'en-tête, s'il y en a.

## `POST /messages`

Réponse identique à `serve`. Le SMS suit la file de la démo et atteint un état final simulé.
`ignoreOptOut` se comporte comme avec `serve`.
