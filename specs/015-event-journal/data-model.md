# Data Model: Journal d'événements (015)

## Migration 6 — table `event`

```sql
CREATE TABLE event (
	seq       INTEGER PRIMARY KEY AUTOINCREMENT,
	at        TEXT    NOT NULL,                 -- tsLayout, UTC
	source    TEXT    NOT NULL CHECK (source IN ('cli', 'serve', 'api', 'console', 'demo', 'backfill')),
	name      TEXT    NOT NULL,
	level     TEXT    NOT NULL CHECK (level IN ('info', 'warn', 'error')),
	queue     TEXT    NOT NULL,
	sms_id    INTEGER,                          -- SMS envoyé concerné (pas de clé étrangère)
	inbox_id  INTEGER,                          -- SMS reçu concerné (pas de clé étrangère)
	ref       INTEGER,                          -- SMS lié (rejeu : le nouveau SMS)
	priority  TEXT    CHECK (priority IS NULL OR priority IN ('low', 'high', 'urgent')),
	state     TEXT,
	count     INTEGER,
	events    INTEGER,                          -- history_pruned : événements effacés
	cause     TEXT    CHECK (cause IS NULL OR length(cause) <= 200),
	retry_in  TEXT
);
CREATE INDEX event_at  ON event (at);
CREATE INDEX event_sms ON event (sms_id) WHERE sms_id IS NOT NULL;
CREATE INDEX event_ref ON event (ref) WHERE ref IS NOT NULL;
CREATE INDEX event_inbox ON event (inbox_id) WHERE inbox_id IS NOT NULL;
-- + reprise (R9) : un événement d'issue par SMS terminé conservé, source 'backfill'
```

- Pas de clé étrangère vers `sms`/`inbox` : un événement survit à l'effacement manuel du SMS
  (il ne contient aucune donnée personnelle) ; seule la conservation l'efface.
- Aucune colonne pour un numéro, un texte, un alias, un nom de groupe ou une adresse Bluetooth.

## Entité Événement (`event`, Go)

| Champ Go | Colonne | JSON | Règle |
|----------|---------|------|-------|
| `Seq` | `seq` | `seq` | croissant, jamais réutilisé (`AUTOINCREMENT`) ; l'ordre des `seq` est l'ordre des commits |
| `Time` | `at` | `time` | date du fait (`st.now()`) |
| `Source` | `source` | `source` | `cli`, `serve`, `api`, `console`, `demo`, `backfill` (affiché « reprise ») |
| `Event` | `name` | `event` | un nom du catalogue `eventKinds` (ci-dessous) |
| `Level` | `level` | `level` | dérivé du nom via le catalogue, jamais fourni par l'appelant |
| `Queue` | `queue` | `queue` | file du `store` |
| `ID` | `sms_id` ou `inbox_id` | `id` | `inbox_id` pour `sms_received` et `opt_out_applied`, `sms_id` sinon (R12) |
| `Ref` | `ref` | `ref` | `replayed` : le nouveau SMS |
| `Priority`, `State` | idem | idem | état de l'SMS après le fait |
| `Count` | `count` | `count` | nombres (relève, purges, nettoyage : SMS effacés) |
| `Events` | `events` | `events` | `history_pruned` uniquement |
| `Cause` | `cause` | `cause` | passée par `scrubNumbers`, ≤ 200 caractères (R13) |
| `RetryIn` | `retry_in` | `retry_in` | `connect_failed` uniquement |

## Catalogue `eventKinds`

| Nom | Libellé | Niveau | Changement d'état (même transaction) | Champs |
|-----|---------|--------|--------------------------------------|--------|
| `started` | démarré | info | — | |
| `stopped` | arrêté | info | — | |
| `enqueued` | mis en file | info | insertion de l'SMS (une fois par SMS, FR-005a) | id, priority, state |
| `sent` | envoyé | info | `finish` | id, priority, state |
| `rejected` | rejeté | warn | `finish` | id, priority, state, cause |
| `unknown` | résultat inconnu | error | `finish`, `recoverOrphans` | id, priority, state, cause |
| `expired` | expiré | warn | `expireDue` | id, priority, state |
| `cancelled` | annulé | info | `cancel`, `cancelMessage`, `cancelOptedOut` | id, priority, state, cause (refus) |
| `priority_changed` | priorité changée | info | `setPriority` | id, priority (nouvelle), state |
| `replayed` | rejoué | info | `replay` (+ `enqueued` du nouveau SMS) | id (original), ref (nouveau) |
| `deleted` | SMS effacé | info | `deleteSMS` (un par SMS) | id, state (avant effacement) |
| `queue_purged` | file vidée | warn | `purgeQueue` | count |
| `history_pruned` | historique nettoyé | info | `cleanup` (si > 0) | count (SMS), events |
| `connect_failed` | connexion impossible | warn | `recordConnectFailure` | id, cause, retry_in |
| `phone_back` | téléphone de retour | info | — | |
| `sms_received` | SMS reçu | info | `insertReceived` | id (reçu) |
| `inbox_fetched` | relève | info | — | count |
| `inbox_failed` | relève impossible | warn | — | cause |
| `inbox_unread_restored` | remis en non lu | info | — | count |
| `inbox_pruned` | SMS reçus effacés | info | `pruneInbox` (conservation) | count |
| `inbox_purged` | SMS reçus purgés | warn | `purgeReceived` (commande) | count |
| `opt_out_applied` | désinscription appliquée | warn | `applyStop` (si un contact change) | id (reçu) |

Les niveaux existants (`logs.go` : warn pour rejected, expired, connect_failed, inbox_failed ;
error pour unknown ; info sinon) sont repris tels quels ; les libellés restent ≤ 20 caractères
(« connexion impossible ») pour l'affichage en direct.

## Curseur de lecture

- Valeur : `seq` du dernier événement lu (0 = rien lu).
- `journalFollower{st, cursor, bell, watcher}` : `next(ctx)` attend un réveil (cloche du
  processus, inotify, ou 1 s) puis lit `seq > cursor ORDER BY seq LIMIT 500`.
- Départ : `serve` et `events --follow` partent de `max(seq)` (rien d'antérieur n'est réécrit) ;
  un client de l'API choisit son `after`.
- Trou de conservation : `cursor < min(seq) - 1` ⇒ `missed`.

## Transitions et invariants

- Un événement est inséré, jamais modifié ; effacé seulement par `cleanup`, par préfixe de `seq`.
- Chaque changement d'état listé ci-dessus et son événement sont dans la même transaction.
- `store.change` rend les événements consignés (avec `seq`) après commit, puis sonne la cloche.
- La reprise (R9) ne s'exécute qu'une fois (dans la migration 6), et après le remplissage d'une
  base de démo neuve.
