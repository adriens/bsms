# Research: Tableau de bord façon Grafana

## R1 — Rendu des graphiques

- **Decision**: SVG calculé en Go côté serveur, rendu dans les gabarits (comme l'histogramme de
  la 010). Courbes = `<polyline>` pour le trait, `<path>` fermé pour le remplissage (opacité
  0,15). Géométrie dans `charts.go`, fonctions pures testées.
- **Rationale**: aucune dépendance, page lisible sans JS, compatible CSP stricte, rendu
  identique dans le fragment htmx. « Pas d'usine à gaz ».
- **Alternatives considered**: uPlot, Chart.js (JS tiers, licence et CSP à gérer, rien sans JS) ;
  canvas maison (pas de rendu sans JS, accessibilité à refaire).

## R2 — Direct

- **Decision**: `app.js` ouvre `EventSource("/events/stream")` (même origine, identifiants
  Basic réutilisés par le navigateur). À chaque message, il émet après 300 ms de calme
  l'événement htmx `bsms:refresh` sur `body` ; la zone `#live` a
  `hx-trigger="bsms:refresh from:body, every 30s"`. Le serveur ne pousse jamais de HTML.
- **Rationale**: le flux existe (#141), la zone et son empreinte (204 si rien ne change)
  existent ; le fil d'événements est relu depuis la base, donc ni perte ni doublon après une
  reconnexion (FR-018). 300 ms regroupent une rafale d'envois en une requête.
- **Alternatives considered**: `hx-ext="sse"` (extension htmx à embarquer en plus) ; pousser des
  fragments HTML dans le flux (duplique le rendu, casse le contrat JSON du flux).

## R3 — Sélecteur de rafraîchissement

- **Decision**: paramètre d'URL `refresh` = `live` (défaut), `30s`, `1m`, `off`, comme
  `period`. Le serveur écrit `hx-trigger` selon la valeur : `live` → SSE + `every 30s` (repli),
  `30s`/`1m` → `every 30s`/`every 60s` sans SSE, `off` → aucun déclencheur. `app.js` lit
  `data-refresh` sur la zone pour ouvrir ou non le flux. Valeur inconnue → `live`.
- **Rationale**: pas d'état caché côté client ; l'URL est partageable ; fonctionne au
  rechargement.
- **Alternatives considered**: `localStorage` (invisible dans l'URL, plus de JS).

## R4 — Périodes et intervalles

- **Decision**:

  | Période | Intervalle | Nombre | Alignement (heure locale) |
  |---|---|---|---|
  | `15m` | 30 s | 30 | seconde 0 ou 30 |
  | `1h` | 1 min | 60 | minute |
  | `6h` | 10 min | 36 | minute multiple de 10 |
  | `24h` | 1 h | 24 | heure (inchangé) |
  | `7d` | 6 h | 28 | 0 h, 6 h, 12 h, 18 h |

  Le dernier intervalle contient `now` ; la période va du début du premier intervalle à `now`,
  la précédente a la même durée (règle de la 010). Alignement par `time.Date` sur l'heure
  murale locale (fuseaux à 30 ou 45 min corrects). `parsePeriod` : valeur inconnue → `24h`.
- **Rationale**: 24 à 60 points par courbe, lisible sur 720 px ; `24h` garde son sens pour les
  scripts.
- **Alternatives considered**: `7d` par jour (7 points, trop grossier pour une courbe) ;
  fenêtres glissantes non alignées (graduations illisibles).
- **Conséquence**: en `7d`, `from` passe du début du jour J-6 au début de la tranche de 6 h
  d'il y a 7 jours ; le champ garde son nom et son type (FR-022), changement noté au README.

## R5 — Courbe de la file

- **Decision**: une requête
  `SELECT enqueued_at, finished_at FROM sms WHERE queue = ? AND enqueued_at < :to AND
  (finished_at IS NULL OR finished_at >= :from)`, puis pour chaque intervalle, la valeur à sa
  fin (ou à `now` pour le dernier) = SMS mis en file avant cet instant et non finis à cet
  instant. Tout état final (y compris annulé et DLQ) sort de la file. La dernière valeur égale
  `pending + sending` actuel.
- **Rationale**: aucune donnée nouvelle (Q1) ; une seule requête bornée par la période.
- **Alternatives considered**: historiser la file (nouvelle table, rétention à gérer).
- **Performance**: pas d'index ajouté a priori. Un test de charge (100 000 SMS, période `7d`)
  garde SC-004 ; s'il dépasse 1 s, ajouter `CREATE INDEX sms_enqueued ON sms (queue,
  enqueued_at)` par migration versionnée.

## R6 — Courbes miniatures des panneaux

- **Decision**: chaque panneau chiffré reçoit la série de ses intervalles : envoyés, rejetés,
  inconnus, expirés (compteurs séparés dans `bucket`), reçus (`received_at` par intervalle, une
  requête), file (R5). Polyline 120×28, sans axe. Signal, batterie, stockage : valeur seule.
- **Rationale**: mêmes intervalles que la série principale, donc cohérence visuelle et une
  seule passe sur les données.

## R7 — Thème

- **Decision**: `data-theme="dark|light"` sur `<html>`, sombre par défaut (y compris sans JS).
  `theme.js` (chargé sans `defer`, quelques lignes) applique la valeur de
  `localStorage["bsms-theme"]` avant l'affichage ; le bouton bascule et enregistre. Variables
  CSS par thème ; palette sombre façon Grafana (fond `#111217`, panneaux `#181b1f`) avec les
  couleurs de la marque ; séries : envoyés vert, échecs rouge, expirés ambre, file violet.
  Même layout pour accueil et 404 (Q5).
- **Rationale**: CSP sans script en ligne ; script synchrone minuscule pour éviter le flash.
- **Alternatives considered**: `prefers-color-scheme` (la spec impose sombre par défaut) ;
  cookie lu par le serveur (plus de code serveur pour rien).

## R8 — Infobulles

- **Decision**: panneaux : icône « ⓘ » focalisable (`tabindex="0"`, `aria-describedby`) avec
  bulle CSS au survol et au focus, et `title` en secours. Série temporelle : un rectangle
  transparent par intervalle, focalisable, avec `<title>` (début et valeurs) ; le tableau
  `sr-only` de la 010 reste. Aucun JS requis.
- **Rationale**: FR-008 et FR-016 sans JS ni bibliothèque.

## R9 — Rangées Téléphone et Stockage

- **Decision**: Téléphone : `serviceState` (phase, délai) + `networkLoop.health()` (signal
  0–5 → barres `signal-1` bornées 0–4, batterie, itinérance, heure de lecture), seuil
  `networkConfig().BatteryLow`. L'opérateur n'est jamais lu par le gabarit. Sans lecture
  réseau (`network` nil, désactivé ou démo sans lecture) : « inconnu ». Stockage :
  `storagePoints()` (déjà utilisé par `/metrics`), alerte si aucune sauvegarde ou dernière
  > 48 h.
- **Rationale**: réutilise les sources de `/health` et `/metrics` ; rien de nouveau collecté.

## R10 — Voyant du direct

- **Decision**: pastille dans l'en-tête : « direct » (vert, `EventSource` ouvert),
  « reconnexion » (ambre, `onerror`, le navigateur relance selon `retry: 3000`), « arrêté »
  (gris, `refresh` ≠ `live`), « rafraîchi toutes les 30 s » sans JS ou sans flux. Le bandeau
  « Service injoignable » de la 010 reste pour les échecs htmx.
