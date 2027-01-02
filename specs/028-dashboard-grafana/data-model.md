# Data Model: Tableau de bord façon Grafana

Aucune table ni migration. Structures Go en mémoire, calculées à chaque requête.

## period (metrics.go)

| Champ | Type | Règle |
|---|---|---|
| Name | string | `15m`, `1h`, `6h`, `24h` (défaut), `7d` ; inconnu → `24h` |
| Step | time.Duration | 30 s, 1 min, 10 min, 1 h, 6 h (research R4) |
| Count | int | 30, 60, 36, 24, 28 |
| Label | string | « 15 min », « 1 h », « 6 h », « 24 h », « 7 j » |

`start(now, loc)` aligne sur l'heure murale locale ; période précédente = même durée juste avant.

## bucket (metrics.go, étendu)

| Champ | Type | Note |
|---|---|---|
| Start | time.Time | début de l'intervalle (local) |
| Sent, Rejected, Unknown, Expired | int | SMS finis dans l'intervalle, par état |
| Failed() | int | Rejected + Unknown (série « échecs ») |
| Received | int | reçus (`received_at`) ; 0 si réception coupée |
| Queued | int | SMS en file à la fin de l'intervalle (ou à `now`) — R5 |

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

Period, Periods (5 liens), Refresh, Refreshes (4 liens), State, Label, Rows, Chart
(timeSeries), Queue (Rows, Total), Feed, Retention, Live (pollZone avec déclencheur selon
Refresh).

## Transitions du direct (app.js)

`arrêté` (refresh ≠ live) · `connecté` (onopen) → `reconnexion` (onerror) → `connecté`
(onopen, puis `bsms:refresh` immédiat pour rattraper).
