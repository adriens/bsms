# Research: SMS reçus en direct

## R1 — Réveil de `--follow`

- **Decision**: réutiliser `st.follow` (suiveur du journal) filtré sur `sms_received` ; à chaque
  réveil, relire `inbox` avec le filtre de l'utilisateur et `AfterID` = dernier id affiché.
- **Rationale**: `sms_received` est écrit dans la même transaction que le SMS : un événement
  garantit que le SMS est lisible. Le suiveur apporte déjà la cloche du processus, inotify sur
  la base et son `-wal`, et la relecture de sécurité chaque seconde (< 2 s garanti).
- **Alternatives**: un second observateur inotify dédié à `inbox` (doublon de code) ;
  interrogation pure toutes les secondes (plus lent, plus de lectures).

## R2 — Ordre et unicité

- **Decision**: affichage initial = `listReceived` (limite, filtres) inversé ; curseur = id
  maximal en base au départ (pas seulement parmi les SMS affichés), puis `AfterID`.
- **Rationale**: les ids croissent à l'insertion ; un SMS relevé en retard (date ancienne)
  s'affiche quand même, une seule fois. Démarrer au max global évite de réafficher des SMS
  filtrés par `--limit`.

## R3 — Relève active

- **Decision**: `inbox fetch --watch` tient un verrou `flock` exclusif sur `<db>.watch.lock`
  pendant la boucle ; `--follow` teste ce verrou et `readServeState`. Réception désactivée :
  l'indication `inboxDisabledHint`. Avertissement une seule fois, au démarrage.
- **Rationale**: même mécanisme que `serve` (verrou libéré par le noyau à la mort du
  processus, aucun faux positif durable). Les événements `inbox_fetched` ne suffisent pas :
  une relève sans nouveau SMS n'en écrit aucun.

## R4 — Écriture du fichier

- **Decision**: dans `fetcher.run`, après `insertReceived` avec `isNew`, relire le SMS
  (`getReceived` + `receivedWithSenders`), `json.Marshal` + `\n`, `os.OpenFile(O_WRONLY|
  O_APPEND|O_CREATE, 0600)` à chaque SMS, un seul `Write`, puis `Close`. Dossier parent créé
  en 0700 (`MkdirAll`).
- **Rationale**: un seul point d'entrée pour `serve`, `fetch` et `fetch --watch` ; ouvrir à
  chaque SMS suit un fichier recréé ou tronqué (logrotate, avec ou sans `copytruncate`) sans
  signal ; `O_APPEND` + un seul `write` garde des lignes entières même avec plusieurs
  écrivains. Seul un SMS nouveau est écrit : jamais de doublon.
- **Alternatives**: écrire depuis le suiveur du journal dans `serve` (manquerait
  `inbox fetch`) ; garder le fichier ouvert (ne suit pas la rotation).

## R5 — Échec d'écriture

- **Decision**: l'échec ne remonte pas dans `run` ; il est mémorisé dans `fetchResult`
  (`FileError`), enregistré une fois par relève comme `inbox_file_failed` (cause technique,
  `homeless` appliqué au chemin), et `inbox fetch` l'affiche sur stderr. `serve` l'affiche déjà
  via son journal.
- **Rationale**: le SMS est en base ; un disque plein ne doit pas faire répéter l'événement pour
  chaque SMS.

## R6 — Réglage `inbox.file`

- **Decision**: validation : vide (désactivé) ou chemin absolu après développement de `~` ;
  sinon code 2. `setSetting` enregistre la forme développée ; `config unset` ou `""`
  désactivent. `bsms about` montre le chemin (`~` pour le dossier personnel).
- **Rationale**: un chemin relatif dépendrait du dossier de lancement de `serve`.

## R7 — Masquage

- **Decision**: `--follow` passe par `a.show()` (masquage d'affichage) ; le fichier, comme
  `--json`, contient toujours les données complètes.
