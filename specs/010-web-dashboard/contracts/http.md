# Contrat HTTP : accueil et tableau de bord

S'ajoute à [007 contracts/http.md](../../007-local-api/contracts/http.md). Toutes les routes
passent par le contrôle `Host` existant (421 sinon). Pages et fragments : `Cache-Control:
no-store` et les en-têtes de sécurité de [research R10](../research.md#r10--sécurité-des-pages).

| Méthode | Route | Auth | Réponse |
|---------|-------|------|---------|
| GET | `/` | non | page d'accueil HTML |
| GET | `/?part=status&v=<empreinte>` | non | fragment d'état, ou 204 si inchangé |
| GET | `/dashboard` | Basic | page HTML, ou résumé JSON (`Accept: application/json`) |
| GET | `/dashboard/live?period=&v=` | Basic | fragment des sections, ou 204 si inchangé |
| GET | `/ui/{fichier}` | non | ressources statiques embarquées |
| * | toute autre adresse | — | 404 (HTML si `Accept` contient `text/html`, sinon réponse actuelle) ; 405 et routes de l'API inchangés |

## `GET /`

Page HTML : logo, version, état de l'envoi, nombre de SMS en attente (mêmes informations que
`/health`, rien de plus), liens vers `/docs/`, `/openapi.json`, `/health`, `/dashboard` et le
dépôt. La zone d'état se recharge par `GET /?part=status` toutes les 2 s (htmx).

## `GET /dashboard`

- Sans identifiants valides : **401**, `WWW-Authenticate: Basic realm="bsms", charset="UTF-8"`
  (le navigateur demande les identifiants), corps d'erreur JSON actuel.
- `period` : `24h` (défaut) ou `7d` ; toute autre valeur → `24h`.
- Négociation : JSON si le premier type accepté est `application/json`, HTML sinon.
  `Vary: Accept`.

### Résumé JSON (FR-017a)

```json
{
  "version": "0.12.0",
  "queue": "default",
  "period": "24h",
  "from": "2026-12-30T18:00:00+11:00",
  "to": "2026-12-31T18:00:00+11:00",
  "sender": { "phase": "waiting", "poll": true, "retry_at": null },
  "queued": { "pending": 3, "sending": 0 },
  "dlq": 2,
  "finished": { "sent": 12, "rejected": 1, "unknown": 0, "expired": 0 },
  "delta": { "sent": 4, "rejected": 1, "unknown": 0, "expired": -1 },
  "retained_since": "2026-12-01T18:00:00+11:00"
}
```

- `sender.phase` : `connecting`, `sending`, `pausing`, `waiting`, `retrying`, `stopping` ou `disabled`.
- `delta` vaut `null` quand la période précédente dépasse la conservation.
- `retained_since` : date de la plus ancienne donnée gardée, `null` quand la conservation est illimitée (par défaut).
- Aucun numéro, alias, nom, texte ni identifiant de message client.

## `GET /dashboard/live`

Fragment HTML qui remplace la zone dynamique (`hx-swap="outerHTML"`) : état, six chiffres,
file (100 lignes + total), histogramme, fil (50 événements). Il porte sa propre empreinte
dans son `hx-get`. **204** sans corps si `v` égale l'empreinte actuelle. 401 comme ci-dessus.

## `GET /ui/{fichier}`

`htmx.min.js`, `app.js`, `style.css`, `logo.svg`, `favicon.svg`, `htmx-LICENSE`,
`VERSION`. `Cache-Control: public, max-age=3600`. Fichier inconnu → 404.

## Journal

Les réponses 2xx aux requêtes `HX-Request: true` sur `/?part=status` et `/dashboard/live` ne
sont pas journalisées ; tout le reste l'est comme aujourd'hui (méthode, motif de route,
statut, durée).
