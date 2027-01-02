# Contrat HTTP : tableau de bord

Routes inchangées (`api.go`) : `GET /dashboard`, `GET /dashboard/live`, `GET /ui/*`.
Authentification Basic de l'API (FR-001) ; `/ui/*` public (ressources statiques).

## Paramètres (les deux routes)

| Paramètre | Valeurs | Défaut | Invalide |
|---|---|---|---|
| `period` | `5m`, `15m`, `1h`, `6h`, `24h`, `7d` | `24h` | → `24h` (pas d'erreur, comme la 010) |
| `refresh` | `live`, `30s`, `1m`, `off` | `live` | → `live` |

Les liens des sélecteurs conservent l'autre paramètre (`?period=1h&refresh=off`).

## GET /dashboard (HTML)

- `200`, `text/html`, en-têtes de `securityHeaders` : CSP
  `default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; frame-ancestors 'none'`,
  `no-store`, `nosniff`, `no-referrer`. Aucun style ni script en ligne : couleurs SVG par
  classes CSS ou attributs de présentation (`fill`, `stroke`), jamais `style=""`.
- `<html data-theme="dark">` ; `<head>` charge `/ui/theme.js` **sans** `defer` avant
  `/ui/style.css`, puis `/ui/htmx.min.js` et `/ui/app.js` en `defer`.
- Zone `#live` : `hx-get="/dashboard/live?period=…&refresh=…"`, `data-refresh="<refresh>"`,
  `hx-trigger` selon `refresh` :

  | refresh | hx-trigger | SSE ouvert par app.js |
  |---|---|---|
  | `live` | `bsms:refresh from:body, every 1s` | oui |
  | `30s` | `every 30s` | non |
  | `1m` | `every 60s` | non |
  | `off` | aucun (attribut absent) | non |

- Contenu : en-tête (titre, sélecteur période, sélecteur rafraîchissement, voyant
  `#live-status`), puis `#live` ; la barre commune à toutes les pages porte le lien
  « Supervision » (README `#supervision-metrics`), `#notify-toggle` (caché sans l'API
  Notification) et la bascule thème `#theme-toggle`
  (rangées de `#live` : cf. [panels.md](panels.md)).
- Bandeau SIMULATION (démo) et badge masqué (014) conservés.

## GET /dashboard/live (fragment)

- Contenu de `#live` seul. Empreinte inchangée (010) : `204` si rien n'a changé depuis la
  dernière réponse à ce client, sinon `200`. L'empreinte inclut `period` et `refresh`.

## GET /dashboard (JSON, `Accept: application/json`)

Compatible 010 (FR-022) : mêmes champs, mêmes types. Changements :

- `period` accepte les 6 valeurs (`5m` en plus) et renvoie la valeur retenue.
- `from` : début du premier intervalle aligné (R4). En `7d`, il devient le début de la
  tranche de 6 h d'il y a 7 jours (au lieu du début du jour J-6) ; noté au README.
- `finished`, `delta`, `received` portent sur la période choisie, comparée à la
  précédente de même durée.

Aucun nouveau champ n'est obligatoire ; les séries ne sont pas exposées en JSON. Les
intégrations (Collector OpenTelemetry #140, `bsms top` #132) lisent `/metrics` (FR-025).

## Direct (app.js)

- `new EventSource("/events/stream")` seulement si `#live[data-refresh=live]`.
- Chaque message (hors `: ping`) → après 300 ms sans autre message,
  `htmx.trigger(document.body, "bsms:refresh")`. `onopen` → voyant « direct » et un
  `bsms:refresh` immédiat (rattrapage). `onerror` → voyant « reconnexion ».
- Le flux n'est jamais lu pour son contenu : le HTML vient toujours de `/dashboard/live`.

## Thème

- `/ui/theme.js` : lit `localStorage["bsms-theme"]` (`dark`/`light`), pose
  `document.documentElement.dataset.theme`, branche `#theme-toggle` (DOMContentLoaded).
- Même `layout.html` pour `/` et la 404 (FR-005).

## Confidentialité (FR-002, SC-006)

HTML, fragment et JSON : ni numéro, alias, nom, texte, identifiant client, adresse
Bluetooth ni opérateur. Seul `#<id>` interne. Test sur données fictives connues.
