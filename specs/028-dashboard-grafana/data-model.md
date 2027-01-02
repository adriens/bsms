# Data Model: Tableau de bord façon Grafana

Aucune table. Structures Go en mémoire, calculées à chaque requête à partir des vues de
reporting (research R11).

## fact_message (report.go, migration 13)

Vue existante, recréée avec deux colonnes ; les autres sont inchangées.

| Colonne | Type | Règle |
|---|---|---|
| enqueued_utc | texte `AAAA-MM-JJ HH:MM:SS` UTC | mise en file (`out`) ; NULL pour `in` |
| finished_utc | texte `AAAA-MM-JJ HH:MM:SS` UTC | fin (`out` fini) ; NULL si en file ou pour `in` |

Détail non agrégé (une ligne par SMS) ; sert aussi de référence aux tests d'égalité.

## agg_message_minute (report.go, migration 13)

| Colonne | Type | Règle |
|---|---|---|
| minute_utc | texte `AAAA-MM-JJTHH:MM:00Z` | minute de `at_utc` de `fact_message` ; indexée (research R12) |
| direction | texte | `in`, `out` |
| state | texte | état final pour `out` (`sent`, `rejected`, `unknown`, `expired`, …) ; `received` pour `in` |
| queue, priority, origin | texte | codes de `fact_message` ; NULL pour `in` sauf `origin` |
| messages | entier ≥ 1 | SMS de la minute |
| segments | entier | somme ; NULL pour `in` |
| latency_s_sum | réel | somme de `latency_s` ; NULL pour `in` |

Contrainte : pour toute plage, `SUM(messages)` = `COUNT(*)` de `fact_message` sur la même plage.

## agg_queue_minute (report.go, migration 13)

| Colonne | Type | Règle |
|---|---|---|
| minute_utc | texte `AAAA-MM-JJTHH:MM:00Z` | minute d'entrée ou de sortie ; indexée avec `queue` |
| queue | texte | file |
| enqueued | entier ≥ 0 | SMS mis en file dans la minute |
| finished | entier ≥ 0 | SMS sortis de la file dans la minute (tout état final) |

Profondeur à l'instant T = `SUM(enqueued - finished)` des minutes < T (research R5).

## period (metrics.go)

| Champ | Type | Règle |
|---|---|---|
| Name | string | `5m`, `15m`, `1h`, `6h`, `24h` (défaut), `7d` ; inconnu → `24h` |
| Step | time.Duration | 1 s, 1 min, 1 min, 10 min, 1 h, 6 h (research R4, R13) |
| Count | int | 300, 15, 60, 36, 24, 28 |
| Label | string | « 5 min », « 15 min », « 1 h », « 6 h », « 24 h », « 7 j » |

`start(now, loc)` aligne sur l'heure murale locale ; période précédente = même durée juste avant.

## bucket (metrics.go, étendu)

| Champ | Type | Note |
|---|---|---|
| Start | time.Time | début de l'intervalle (local) |
| Sent, Rejected, Unknown, Expired | int | SMS finis dans l'intervalle, par état (`agg_message_minute.messages`, `out`) |
| Failed() | int | Rejected + Unknown (série « échecs ») |
| Received | int | reçus (`agg_message_minute.messages`, `in`) ; 0 si réception coupée |

Période `5m` (pas de 1 s) : les intervalles viennent de `fact_message` groupée par `at_utc`
(seconde UTC), jamais d'une vue d'agrégat (research R13).
| Queued | int | SMS en file à la fin de l'intervalle (ou à `now`), par `agg_queue_minute.enqueued` et `agg_queue_minute.finished` — R5 |

## activity (metrics.go, étendu)

Champs actuels conservés (Finished, Previous, Delta, Pending, Sending, DLQ, RetainedSince,
Points, InboxEnabled, Received, ReceivedDelta). `Period` devient un `period` (nom conservé dans
le JSON). `Buckets` porte les champs ci-dessus.

## panel (web.go)

| Champ | Type | Note |
|---|---|---|
| ID | string | stable (`sent`, `rejected`, `unknown`, `expired`, `received`, `queue`, `dlq`, `sender`, `signal`, `battery`, `roaming`, `db`, `backups`, `backup-age`) |
| Title | string | avec la période si chiffré : « Envoyés · 24 h » |
| Value | string | valeur formatée (« 12 », « 1,2 Mo », « 78 % », « inconnu ») |
| Delta | *int | nil → « — » (période précédente hors historique) ; absent pour les valeurs actuelles |
| Spark | []int | valeurs par intervalle ; vide pour valeurs actuelles ; dessinée par `charts.go` (`sparkline`), sans HTML construit à la main |
| Help | string | infobulle : ce qui est compté et ce qui ne l'est pas (contracts/panels.md) |
| Level | string | `ok`, `alert`, `off` |
| Note | string | précision (« nouvel essai dans 2 min », « lu à 14:02 ») |

## row (web.go)

Titre + `[]panel`, dans l'ordre : Envoi, Activité, File et événements, Réception, Téléphone,
Stockage.

## timeSeries (charts.go)

| Champ | Type | Note |
|---|---|---|
| Series | []series{Name, Class, Points []int} | envoyés, échecs, expirés |
| Ticks | []tick{X, Label} | graduations locales (R4) |
| Hits | []hit{X, W, Title} | zones de survol/focus, `<title>` = début + valeurs |
| Max | int | échelle Y (≥ 1) ; Empty = Max == 0 |

## dashboardData (web.go, refondu)

Period, Periods (6 liens), Refresh, Refreshes (4 liens), State, Label, Rows, Chart
(timeSeries), Queue (Rows, Total), Feed, Retention, Live (pollZone avec déclencheur selon
Refresh).

## Transitions du direct (app.js)

`arrêté` (refresh ≠ live) · `connecté` (onopen) → `reconnexion` (onerror) → `connecté`
(onopen, puis `bsms:refresh` immédiat pour rattraper).
