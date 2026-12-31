# Data Model: Page d'accueil et tableau de bord web

Aucune migration : tout est lu dans la table `sms` existante ou gardé en mémoire par `serve`.
Aucune structure ne contient de numéro, d'alias, de nom, de texte ni d'identifiant de message
fourni par un client (FR-013, principe II).

## Mesure (`metric`, `metrics.go`)

Définition statique, une entrée par mesure ([contracts/metrics.md](./contracts/metrics.md)).

| Champ | Type | Règle |
|-------|------|-------|
| `Name` | string | `bsms.` + nom en minuscules à points, unique |
| `Kind` | enum | `counter` (somme croissante) ou `gauge` (valeur instantanée) |
| `Unit` | string | notation UCUM des conventions OTel (`{sms}`) |
| `Description` | string | phrase en français |
| `Attributes` | []string | parmi `bsms.queue`, `bsms.sms.state`, `bsms.sms.priority` uniquement |

## Point de mesure (`metricPoint`)

| Champ | Type | Règle |
|-------|------|-------|
| `Metric` | string | `Name` d'une mesure déclarée (sinon erreur de programmation, testée) |
| `Attributes` | map[string]string | clés déclarées par la mesure, valeurs fermées (états, priorités, nom de file) |
| `Value` | int | ≥ 0 |

## Instantané d'activité (`activity`)

Calculé à chaque requête par `store.activity(period, now)`.

| Champ | Type | Règle |
|-------|------|-------|
| `Period` | enum | `24h` ou `7d` |
| `From`, `To` | time | `To` = maintenant, `From` = début de la première tranche (heure pleine il y a 23 h, ou minuit il y a 6 jours, heure locale) : chiffres et histogramme couvrent le même temps |
| `Finished` | map[state]int | SMS terminés dans `[From, To]` : `sent`, `rejected`, `unknown`, `expired` |
| `Previous` | map[state]int | mêmes états dans `[From − (To − From), From)` ; absent si non conservé |
| `Delta` | map[state]int | `Finished − Previous` ; absent si `Previous` absent |
| `Pending`, `Sending` | int | états actuels de la file (pas de période) |
| `DLQ` | int | total actuel `rejected` + `unknown` + `expired` (comme `bsms queue dlq`) |
| `Buckets` | []bucket | 24 heures ou 7 jours, heure locale, du plus ancien au plus récent |
| `RetainedSince` | time | maintenant − `retention` ; sert à l'avertissement de conservation |

`bucket` : `Start` (time), `Sent`, `Failed` (= `rejected` + `unknown`), `Expired` (int).

Règles : un SMS compte dans la période de son `finished_at` ; `cancelled` n'est pas affiché ;
les totaux sont égaux à ceux de `bsms queue` pour la même file (FR-018).

## Événement de file (`event`, existant)

Réutilisé tel quel (`queue.go`) : `Time`, `Event`, `ID`, `Queue`, `Priority`, `State`,
`Cause`, `RetryIn`. Le niveau affiché vient de `eventLevels` (`logs.go`).

## Fil d'événements (`eventRing`)

| Champ | Type | Règle |
|-------|------|-------|
| `items` | [50]event | tampon circulaire, le plus récent en tête à l'affichage |
| `mu` | sync.Mutex | ajouts par la passe, lectures par les requêtes |

Cycle de vie : créé au démarrage de `serve`, amorcé par les 50 SMS terminés les plus récents
(événement = état, heure = `finished_at`, cause = `last_error` sauf pour `sent`), puis
alimenté par chaque `event` de la passe ; perdu à l'arrêt.

## État du service (`serviceState`)

| Champ | Type | Règle |
|-------|------|-------|
| `Version` | string | `displayVersion(version)` |
| `Poll` | bool | faux avec `serve --no-poll` |
| `Phase` | livePhase | dernier `liveStatus.Phase` publié par la passe |
| `RetryAt` | time | prochain essai quand `Phase = retrying` |
| `Pending` | int | `countActive` |

Libellés affichés : `sending` → « envoi en cours », `pausing` → « pause entre deux envois »,
`waiting` → « en attente de SMS », `retrying` → « téléphone injoignable, nouvel essai dans … »,
`connecting` → « connexion au téléphone », `Poll = false` → « envoi désactivé ».

## Ligne de file affichée (`queueRow`)

Projection de `queuedSMS` limitée à : `Rank`, `ID`, `Priority`, `State` (`pending` ou
`sending`), `Age` (maintenant − `enqueued_at`), `Deadline`. Ordre : celui de
`queueView(viewQueue)` ; 100 premières lignes + total.
