# Research: Journal d'événements (015)

Sources : code existant de bsms (`queue.go`, `store.go`, `serve.go`, `events.go`, `web.go`,
`inbox*.go`, `tui.go`), driver `modernc.org/sqlite v1.64.0`, spike inotify du 2027-01-01
(deux processus, base WAL temporaire, aucune donnée réelle), échanges avec le mainteneur
(« comme un topic Kafka », `AUTOINCREMENT`).

## R1 — Une table d'événements en ajout seul, « topic » local

- **Decision** : nouvelle table `event` (migration 6) ; `seq INTEGER PRIMARY KEY AUTOINCREMENT`
  sert d'offset ; jamais d'`UPDATE` ; effacement seulement par la conservation (R8), toujours par
  préfixe (`seq <= n`). Chaque lecteur garde son propre curseur (`seq` du dernier lu).
- **Rationale** : SQLite n'a qu'un écrivain à la fois : l'ordre des `seq` est l'ordre des
  commits ; un lecteur qui lit `seq > curseur` ne peut donc pas sauter un événement validé en
  retard (contrairement aux séquences PostgreSQL). `AUTOINCREMENT` garde le plus grand `seq`
  jamais donné dans `sqlite_sequence` : même après l'effacement de toute la table, les `seq` ne
  reculent jamais, et un curseur reste valable. Une insertion annulée (rollback) annule aussi la
  mise à jour de `sqlite_sequence` : pas de trou. Avec l'effacement par préfixe, les `seq`
  présents forment toujours une suite continue `[min, max]` : « sans trou » est vérifiable.
- **Alternatives** : `INTEGER PRIMARY KEY` sans `AUTOINCREMENT` (réutilise les `seq` après un
  effacement complet : un curseur croirait n'avoir rien manqué — rejeté) ; identifiant par date
  (collisions, horloge qui recule) ; un fichier JSON Lines à côté de la base (pas atomique avec
  les changements d'état — rejeté par FR-002).

## R2 — Consigner dans la même transaction que le changement d'état

- **Decision** : toute méthode du `store` qui change un état passe par
  `st.change(func(tx *sql.Tx, rec func(event)) error) ([]event, error)` : `rec` insère
  l'événement dans `tx` (avec `RETURNING seq`) ; au commit, la méthode rend les événements
  consignés et sonne la cloche du processus (R4). Les requêtes `UPDATE … RETURNING` aujourd'hui
  exécutées sur `st.db` (`expireDue`, `recoverOrphans`, `cancelOptedOut`, `finish`,
  `updatePending`, `purgeQueue`, `cancelMessage`) passent sur `tx` via un `querier` commun à
  `*sql.DB` et `*sql.Tx`.
- **Rationale** : FR-002 : le fait et sa trace réussissent ou échouent ensemble. La base n'a
  qu'une connexion (`SetMaxOpenConns(1)`) : utiliser `st.db` dans une transaction bloquerait ;
  le `querier` l'évite. Le surcoût est une insertion par changement, dans une transaction déjà
  ouverte, sous `synchronous(FULL)` déjà payé (SC-005, mesuré par benchmark).
- **Alternatives** : triggers SQL sur `sms`/`inbox` (ne connaissent ni l'origine ni la cause
  nettoyée, et les événements sans changement d'état resteraient à part — rejeté) ; hooks
  `RegisterCommitHook`/`RegisterPreUpdateHook` du driver (appelés avant la fin du commit, même
  connexion seulement, et sans l'origine — rejeté) ; consigner après coup (perte possible entre
  les deux — rejeté par FR-001/FR-002).
- **Mesure (SC-005, T036)** : `go test -bench 'Pass(Journal|NoJournal)'` (queue_test.go), passe
  de 200 SMS avec un téléphone factice **sans aucun délai**, exécutions alternées (i5-1135G7) :
  le journal coûte ≈ 58 µs par SMS (≈ 67 µs avant de préparer l'`INSERT` une fois par base,
  `st.addEvent`), soit ≈ 10 % d'une passe où seule la base compte (médiane de 6 paires, bruit
  ± 10 %). Un SMS réel (Bluetooth, comme `simPhone` de la démo) prend 1 à 3 s : l'écart sur le
  débit d'envoi est inférieur à 0,01 %, très en deçà des 5 % de SC-005.

## R3 — Événements sans changement d'état

- **Decision** : `st.record(e event) (event, error)` : une transaction courte qui n'insère que
  l'événement, pour `started`, `stopped`, `connect_failed`, `phone_back`, `inbox_fetched`,
  `inbox_failed`, `inbox_unread_restored`. `recordConnectFailure` et l'événement
  `connect_failed` partagent la même transaction.
- **Rationale** : ils n'ont pas d'état à protéger, mais passent par le même chemin (consigner
  puis diffuser) pour rester homogènes.

## R4 — Réveiller les lecteurs sans attendre (la « sonnette »)

- **Decision** : la table est la seule source ; le signal dit seulement « va voir ».
  1. **Même processus** : après chaque commit qui a consigné des événements, le `store` sonne un
     `journalBell` (canal tamponné de 1, non bloquant, partagé par les copies du `store`).
  2. **Autres processus** : un `journalWatcher` surveille par inotify le **dossier** de la base
     (`IN_MODIFY | IN_CREATE | IN_MOVED_TO | IN_CLOSE_WRITE`), ne garde que les noms `<base>` et
     `<base>-wal`, et regroupe les rafales (3 notifications par commit au spike) en un réveil.
  3. **Filet** : relecture toutes les secondes quoi qu'il arrive (une requête sur l'index
     primaire, vide si rien n'a bougé) ; c'est aussi le mode complet si inotify est indisponible
     (limite `max_user_watches` atteinte, système de fichiers sans inotify).
  À chaque réveil, le lecteur lit `seq > curseur` par pages de 500 et avance son curseur.
- **Rationale** : spike (deux processus, WAL, `synchronous(FULL)`) : le lecteur voit chaque
  insertion moins de 1 ms après le commit, y compris juste après un
  `wal_checkpoint(TRUNCATE)` (le `-wal` est réécrit depuis le début : nouvelle notification), et
  à la fermeture du dernier écrivain. Surveiller le dossier plutôt que le fichier `-wal` survit à
  sa suppression/recréation. Le filet d'1 s garantit SC-002 (< 2 s) même sans inotify. Un
  réveil pour rien ne coûte qu'une requête vide.
- **Dependency** : `golang.org/x/sys/unix` (inotify), déjà présent dans `go.sum` comme dépendance
  indirecte (v0.50.0) : passe en dépendance directe, aucun nouveau module (principe V). Pur Go,
  compatible `CGO_ENABLED=0`.
- **Alternatives** : polling seul de `PRAGMA data_version` à 500 ms (la console le fait déjà ;
  latence moyenne 250 ms et réveil sur tout changement — gardé pour la console, R10) ;
  `fsnotify` (nouveau module pour un seul appel — rejeté) ; socket Unix de réveil entre
  processus (il faut qu'un écouteur existe, et la table reste à relire — rejeté) ; lire le WAL
  (pages brutes, remis à zéro au checkpoint — impossible).

## R5 — Origine de chaque événement

- **Decision** : le `store` porte un champ `source` ; `st.with(src)` rend une copie superficielle
  (même connexion, même cloche) avec une autre origine. `withStore` (CLI) : `cli` ; `serve` :
  `serve` pour la boucle d'envoi et la relève, `api` pour le serveur HTTP ; console : `console` ;
  générateur de trafic et SMS reçus simulés de la démo : `demo` ; reprise de la migration :
  `backfill`.
- **Rationale** : `serve` partage un seul `store` entre sa boucle et l'API ; une copie par
  composant suffit et évite de passer l'origine à chaque méthode.
- **Alternatives** : paramètre `source` sur chaque méthode (50 signatures changées — rejeté) ;
  `context.Context` porteur (le `store` n'en prend pas aujourd'hui — rejeté).

## R6 — Qui lit le journal, et comment

- **Decision** :
  - **Journal de `serve`** (terminal, logfmt, `--json`) : un `journalFollower` démarre au
    `max(seq)` de l'ouverture (FR-008 : rien d'antérieur n'est réécrit) et écrit chaque
    événement lu, y compris les siens : une seule voie, pas de doublon.
  - **Fil web** : la page lit les 50 derniers événements dans la table à chaque rafraîchissement
    htmx (toutes les 2 s) ; `eventRing` et `seedEvents` sont supprimés (FR-008).
  - **Affichage en direct de `bsms send` et `queue poll`** : reçoit les événements **rendus par
    le commit** de son propre processus (déjà consignés, avec leur `seq`), dans l'ordre, sans
    relire la table : l'affichage reste synchrone avec la barre d'état et le récapitulatif.
  - **`bsms events --follow`** et **`GET /events?after=`** : lecture par curseur (R4, R7).
  - **Console, onglet 7** : lecture de la table sur le rafraîchissement existant (R10).
- **Rationale** : FR-001/FR-007/FR-009 : tout ce qui est montré a été consigné. Le journal de
  `serve` est le seul lecteur qui doit mêler ses événements et ceux des autres : il lit donc
  uniquement la table.

## R7 — API : curseur, pages et trou de conservation

- **Decision** : `GET /events` : avec `after=<seq>`, renvoie les événements `seq > after`
  triés croissants, au plus `limit` (défaut 100, max 1000), avec `last_seq` (dernier renvoyé, ou
  `after` si aucun) et `more` (il en reste). Sans `after`, renvoie les `limit` plus récents,
  toujours triés croissants, pour démarrer un suivi. Si `after < min(seq) - 1` :
  `missed: true` (des événements ont été effacés par la conservation), et la suite disponible.
  Une page est lue dans une seule transaction de lecture : instantané cohérent.
- **Rationale** : FR-013/FR-014 ; comme un consommateur Kafka qui reprend à son offset et reçoit
  « offset out of range ». Les filtres s'appliquent après le curseur ; `last_seq` avance même si
  les filtres masquent des événements, pour que le client ne relise pas les mêmes.
- **Alternatives** : pagination par page/offset (trous et doublons si des événements arrivent —
  rejeté) ; SSE/WebSocket (serveur plus complexe, pas requis — reporté aux webhooks).

## R8 — Conservation et nettoyage régulier

- **Decision** : `st.cleanup()` remplace `purge()` : dans une transaction, efface les SMS
  terminés plus vieux que `retention` (comme aujourd'hui), puis les événements par préfixe :
  `DELETE FROM event WHERE seq <= (SELECT max(seq) FROM event WHERE at < cutoff)` ; s'il a effacé
  quelque chose, consigne `history_pruned` (nombres de SMS et d'événements effacés) dans la
  même transaction. Appelé à l'ouverture de la base (comme `purge` aujourd'hui) et par `serve`
  toutes les heures (`cleanupEvery`).
- **Rationale** : FR-016/FR-017, SC-007. L'effacement par préfixe garde la suite `seq` continue
  même si l'horloge a reculé (R1). Un événement n'est jamais plus vieux que la conservation plus
  une heure.
- **Alternatives** : effacement `WHERE at < cutoff` (trous au milieu si l'horloge recule —
  rejeté) ; durée séparée (rejetée en clarification Q4).

## R9 — Reprise unique à la migration

- **Decision** : la migration 6 crée la table puis insère, en SQL, un événement d'issue par SMS
  terminé encore conservé (`sent`, `rejected`, `unknown`, `expired`, `cancelled`), trié par
  `finished_at, id`, origine `backfill`, date = `finished_at`, cause = `last_error` (sauf
  `sent`). La même fonction SQL sert après le remplissage de la base de démo.
- **Rationale** : FR-018 ; reproduit ce que `seedEvents` montrait, une seule fois, dans la
  transaction de migration (sans perte : principe « migration versionnée »). Les causes
  existantes ne contiennent pas de numéro (`causeOf`) ; elles passent quand même par
  `scrubNumbers` côté Go pour la démo.

## R10 — Console : onglet 7 « journal »

- **Decision** : nouvel onglet en lecture seule (`tui_events.go`), touche `7`, commandes
  `:events` et `:journal`. Rafraîchi par le `tuiTick` existant (500 ms, `PRAGMA data_version`,
  plus un rafraîchissement après chaque action de la console) ; 200 derniers événements, plus
  récents en tête ; filtre `/` sur nom, libellé, origine, niveau, n° de SMS. `Entrée` ouvre le
  SMS concerné : file, historique ou DLQ selon l'état actuel, ou « Reçus ».
- **Rationale** : FR-012a ; le mécanisme de rafraîchissement de la console suffit (< 2 s).

## R11 — Libellés, niveaux et icônes en un seul endroit

- **Decision** : un catalogue `eventKinds` (nom → libellé, niveau, icône) remplace
  `eventLabels` (queue_cli.go), `eventLevels` (logs.go) et `eventSymbols` (live.go). Le niveau
  est aussi stocké dans la table pour filtrer `--level` en SQL. Un test vérifie que chaque nom
  émis a une entrée.
- **Rationale** : FR-015 et US2 scénario 4 : mêmes libellés, niveaux et icônes partout.

## R12 — Compatibilité des sorties JSON existantes

- **Decision** : la ligne JSON d'un événement garde ses champs actuels (`time`, `event`, `id`,
  `queue`, `priority`, `state`, `cause`, `retry_in`, `count`) — `id` reste le SMS concerné
  (envoyé, ou reçu pour `sms_received`, comme aujourd'hui) — et ajoute `seq`, `source`, `level`
  et, selon le cas, `ref` (SMS lié : nouveau SMS d'un rejeu) et `events` (événements effacés).
- **Rationale** : principe V (sorties stables pour les scripts) : on ajoute, on ne renomme pas.
  En base, l'identifiant est rangé dans `sms_id` ou `inbox_id` pour filtrer `--sms` et
  `--received` sans ambiguïté.

## R13 — Protection des données dans le journal

- **Decision** : l'insertion passe toujours `cause` par `scrubNumbers` et la tronque à 200
  caractères ; aucun champ ne reçoit de numéro, texte, alias, nom de groupe ou adresse
  Bluetooth (le `store` n'en met jamais dans `event`). Test : pour chaque nom d'événement, une
  base remplie de données fictives (+6870000xx, textes marqués) ne laisse aucune de ces chaînes
  dans `event` (SC-004).
- **Rationale** : principe II, FR-004.
