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
  `hx-trigger="bsms:refresh from:body, every 1s"` (métriques à la seconde ; l'empreinte
  renvoie 204 tant que rien ne change). Le serveur ne pousse jamais de HTML.
- **Rationale**: le flux existe (#141), la zone et son empreinte (204 si rien ne change)
  existent ; le fil d'événements est relu depuis la base, donc ni perte ni doublon après une
  reconnexion (FR-018). 300 ms regroupent une rafale d'envois en une requête.
- **Alternatives considered**: `hx-ext="sse"` (extension htmx à embarquer en plus) ; pousser des
  fragments HTML dans le flux (duplique le rendu, casse le contrat JSON du flux).

## R3 — Sélecteur de rafraîchissement

- **Decision**: paramètre d'URL `refresh` = `live` (défaut), `30s`, `1m`, `off`, comme
  `period`. Le serveur écrit `hx-trigger` selon la valeur : `live` → SSE + `every 1s`,
  `30s`/`1m` → `every 30s`/`every 60s` sans SSE, `off` → aucun déclencheur. `app.js` lit
  `data-refresh` sur la zone pour ouvrir ou non le flux. Valeur inconnue → `live`.
- **Rationale**: pas d'état caché côté client ; l'URL est partageable ; fonctionne au
  rechargement.
- **Alternatives considered**: `localStorage` (invisible dans l'URL, plus de JS).

## R4 — Périodes et intervalles

- **Decision**:

  | Période | Intervalle | Nombre | Alignement (heure locale) |
  |---|---|---|---|
  | `15m` | 1 min | 15 | minute |
  | `1h` | 1 min | 60 | minute |
  | `6h` | 10 min | 36 | minute multiple de 10 |
  | `24h` | 1 h | 24 | heure (inchangé) |
  | `7d` | 6 h | 28 | 0 h, 6 h, 12 h, 18 h |

  Le dernier intervalle contient `now` ; la période va du début du premier intervalle à `now`,
  la précédente a la même durée (règle de la 010). Alignement par `time.Date` sur l'heure
  murale locale (fuseaux à 30 ou 45 min corrects). `parsePeriod` : valeur inconnue → `24h`.
- **Rationale**: la minute est le grain des vues d'agrégats (R12) ; 15 à 60 points par courbe, lisible sur 720 px ; `24h` garde son sens pour les
  scripts.
- **Alternatives considered**: `7d` par jour (7 points, trop grossier pour une courbe) ;
  fenêtres glissantes non alignées (graduations illisibles).
- **Conséquence**: en `7d`, `from` passe du début du jour J-6 au début de la tranche de 6 h
  d'il y a 7 jours ; le champ garde son nom et son type (FR-022), changement noté au README.

## R5 — Courbe de la file

- **Decision**: lue dans `agg_queue_minute` (R12), qui compte par minute et par file les SMS
  entrés (`enqueued`) et sortis (`finished`, tout état final y compris annulé et DLQ).
  Profondeur au début de la période = `pending + sending` actuel moins les entrées plus les
  sorties de la période (lues par index sur la seule période, SC-004, plutôt que
  `SUM(enqueued - finished)` de tout l'historique) ; puis cumul jusqu'à la fin de chaque
  intervalle (ou `now` pour le dernier). La dernière valeur égale donc `pending + sending` actuel.
- **Rationale**: aucune donnée nouvelle (Q1) ; agrégat défini une fois dans la base, partagé
  avec Rill ; deux requêtes indexées sur la même vue.
- **Alternatives considered**: historiser la file (nouvelle table, rétention à gérer) ;
  intervalles recalculés en Go sur les lignes de `fact_message` (agrégat hors des vues).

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
  (gris, `refresh` ≠ `live`), sans JS, le texte du mode (« rafraîchi chaque seconde », « toutes les 30 s », « chaque
  minute », « arrêté »). Le bandeau
  « Service injoignable » de la 010 reste pour les échecs htmx.

## R11 — Historique lu dans les vues de reporting

- **Decision**: tous les agrégats historiques du tableau de bord (envois finis par état et
  intervalle, reçus, période précédente, courbe de la file) lisent les vues d'agrégats (R12),
  jamais les tables `sms` et `inbox` ; le détail non agrégé lit `fact_message`. Envois : `direction = 'out'`, état final, `at_utc` (= fin) ; reçus :
  `direction = 'in'`, `at_utc` (= réception) ; priorité en code (`low`, `high`, `urgent`).
  Migration 13 : `fact_message` est recréée avec `enqueued_utc` et `finished_utc` (NULL pour
  les reçus), nécessaires à la courbe de la file. L'état courant (file en cours, journal
  récent, téléphone, `/metrics`) n'est pas de l'historique : il reste exposé en direct et non
  agrégé par le tableau de bord, le JSON et l'API, avec ses lectures actuelles partagées avec
  la CLI.
- **Rationale**: règle du projet : tout consommateur de l'historique (tableau de bord, Rill,
  DuckDB, skill) passe par les vues ; une seule définition, des chiffres identiques partout,
  et aucune donnée personnelle exposée par construction.
- **Alternatives considered**: lire les tables (plan initial) : indicateurs calculés deux fois,
  risque d'écart avec Rill ; nouvelle vue dédiée au tableau de bord : doublon de `fact_message`.

## R12 — Vues d'agrégats à la minute et index

- **Decision**: migration 13 ajoute deux vues, grain minute UTC
  (`minute_utc` = `strftime('%Y-%m-%dT%H:%M:00Z', …)`), chaque branche groupant directement
  sur la table avec la même expression que son index :
  - `agg_message_minute` : minute, `direction`, `state`, `queue`, `priority`, `origin`,
    `messages`, `segments`, `latency_s_sum` ; `out` sur `coalesce(finished_at, enqueued_at)`,
    `in` sur `received_at` ; mêmes codes que `fact_message`.
  - `agg_queue_minute` : minute, `queue`, `enqueued`, `finished` ; branche entrées sur
    `enqueued_at`, branche sorties sur `finished_at` (`WHERE finished_at IS NOT NULL`).

  Index (migration 13) sur les expressions exactes :
  `sms (strftime(…, coalesce(finished_at, enqueued_at)))`, `sms (queue, strftime(…, enqueued_at))`,
  `sms (queue, strftime(…, finished_at)) WHERE finished_at IS NOT NULL`,
  `inbox (strftime(…, received_at))`. Le fuseau local s'applique en Go en sommant les minutes
  dans les intervalles (décalages multiples de 15 min : alignement exact).
- **Rationale**: vérifié avec SQLite 3.50 (`EXPLAIN QUERY PLAN`) : un filtre sur `minute_utc`
  descend dans chaque branche groupée et devient `SEARCH … USING INDEX` ; une vue agrégée
  posée sur `fact_message` (`datetime(…)` puis `substr`) fait un `SCAN` complet.
- **Alternatives considered**: agréger au-dessus de `fact_message` (pas d'index possible) ;
  tables d'agrégats tenues par triggers (données dupliquées, pas de vue matérialisée en
  SQLite) ; grain 30 s (pas de sens pour Rill, surcoût).
- **Deux grains** : les courbes et décomptes sont à la minute (la minute en cours est incluse
  et se met à jour en direct) ; le direct reste **événementiel** : chaque événement du flux
  SSE déclenche le rechargement (debounce 300 ms), la file en cours et le journal récent sont
  des lignes individuelles (horodatage stocké à la nanoseconde, affiché à la seconde, ordre par
  `seq`), et le JSON et l'API continuent d'exposer ce détail non agrégé. Rien n'est perdu :
  les vues d'agrégats s'ajoutent aux lignes, elles ne les remplacent pas.
- **Contrôle**: test `EXPLAIN QUERY PLAN` des requêtes du tableau de bord : aucun
  `SCAN sms` ni `SCAN inbox` ; test d'égalité `agg_message_minute` = `fact_message` groupée.

## R13 — Direct à la seconde, API pour `bsms top`

- **Decision**: les agrégats restent à la minute (pas de vue à la seconde). La période `5m`
  (300 points de 1 s) et les compteurs du direct sont calculés depuis `fact_message`, dont
  `at_utc` (`datetime(…)`) est à la seconde : `WHERE at_utc >= ? GROUP BY at_utc, direction,
  state`. Deux index sur les expressions exactes de `at_utc`, ajoutés à la migration 13 (non
  publiée) : `sms (datetime(coalesce(finished_at, enqueued_at)))`, `inbox (datetime(received_at))`.
  En direct, le fragment est redemandé chaque seconde (204 si inchangé) en plus du flux SSE.
  `bsms top` (#132) lit `/metrics`, comme le Collector OpenTelemetry (#140) : une seule API
  de métriques. Il l'interroge chaque seconde et déduit les débits des écarts de compteurs.
  `/metrics` gagne trois jauges : `bsms.sender.state` (label `bsms.sender.phase`, une série par phase, à 1 pour la
  phase actuelle : `active`, `paused`, `waiting`, `unreachable`, `off`), `bsms.phone.signal` (0–5) et `bsms.phone.battery` (%, `_percent` en Prometheus), absentes
  tant que le réseau est inconnu ; jamais l'opérateur.
- **Rationale**: vérifié sur une copie de la base réelle (SQLite 3.50) : `SEARCH inbox USING
  INDEX inbox_at`, `SEARCH sms USING INDEX sms_at`, 0,9 ms. Une seule API de métriques pour la
  page, OpenTelemetry et le terminal : mêmes chiffres partout.
- **Alternatives considered**: vue `agg_message_second` (agrégat de plus, inutile hors direct) ;
  `top` lisant la base ou un JSON dédié (deuxième calcul ou deuxième API, chiffres divergents) ; poussée des compteurs par SSE
  (nouveau format de message, l'empreinte 204 suffit).
- **Contrôle**: `EXPLAIN QUERY PLAN` sans `SCAN sms`/`SCAN inbox` ; série `5m` = `GROUP BY
  at_utc` sur `fact_message` ; jauges Téléphone de `/metrics` = rangée Téléphone de la page, sans opérateur.
