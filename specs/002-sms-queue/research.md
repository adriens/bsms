# Research: File d'attente de SMS avec TTL et priorité

## R1 — Stockage de la file

- **Decision** : SQLite via `modernc.org/sqlite` v1.64.0 (Go pur), base `bsms.db` dans
  `$XDG_CONFIG_HOME/bsms/` (via `os.UserConfigDir`, soit `~/.config/bsms/` par défaut),
  surchargeable par `BSMS_DB`. Dossier `0700`, base et fichiers annexes (`-wal`, `-shm`)
  `0600`. Mode WAL, `busy_timeout` 5 s, `synchronous=FULL`.
- **Rationale** : la constitution (II) impose déjà une base SQLite dédiée sous `~/.config/bsms`,
  avec ces droits ; SQLite donne la durabilité (SC-001) et des transactions multi-processus
  (FR-010). Le pilote Go pur garde `CGO_ENABLED=0` (binaire statique publié par GoReleaser).
  hsms utilise le même pilote, déjà éprouvé sur ce poste.
- **Alternatives** : `mattn/go-sqlite3` (cgo, casse le binaire statique) ; fichier JSON +
  verrou (pas de transactions, réécriture complète, risque de corruption) ; bbolt (pas de
  requêtes triées, dépendance aussi lourde pour moins de service).

## R2 — Moteur de file : maison plutôt que River

- **Decision** : une table `sms` et quelques requêtes SQL ; pas de bibliothèque de file.
- **Rationale** : les besoins sont étroits (4 états actifs, 3 priorités, une file) et les règles
  métier spécifiques (résultat inconnu jamais relancé, arrêt de passe au premier échec de
  connexion, réévaluation de l'ordre avant chaque SMS, rejeu lié). River (utilisé par hsms)
  apporte ses propres tables, migrations, workers et politique de relance qu'il faudrait
  contourner ; 4 dépendances de plus pour ~300 lignes économisées.
- **Alternatives** : River + riversqlite (rejeté ci-dessus) ; goqite (file générique sans
  priorité ni états métier).

## R3 — Un transfert Bluetooth à la fois, tous processus confondus

- **Decision** : verrou de fichier `flock(2)` exclusif (`syscall.Flock`) sur
  `~/.config/bsms/transfer.lock` (`os.UserConfigDir`, dossier `0700`), **indépendant de
  `BSMS_DB`** et de `XDG_RUNTIME_DIR` (souvent absente sous cron mais présente pour un service) :
  deux processus utilisant des bases différentes ou lancés différemment
  partagent le même verrou. Pris autour de toute session MAP : `send` immédiat et passe de
  traitement. Le dossier du verrou est injectable pour les tests. Attente par essais non bloquants (`LOCK_NB`) toutes les 200 ms jusqu'à
  la fin du contexte (`--timeout` pour `send`). Le noyau libère le verrou si le processus meurt.
- **Rationale** : bibliothèque standard, robuste aux plantages, couvre `send` qui n'ouvre pas
  forcément la base. Un verrou SQLite ne couvrirait pas un `send` sans file et serait tenu
  pendant tout le transfert, bloquant les mises en file (SC-005). Un verrou placé à côté de la base serait contourné par
  un second `BSMS_DB`. Le verrou est tenu pendant toute une passe (session unique) : un `send`
  immédiat attend dans la limite de son `--timeout` (comportement prévu par FR-010).
- **Alternatives** : verrou applicatif en base (bail à expiration : complexe, faux positifs) ;
  socket abstraite Unix (moins lisible, même effet).

## R4 — Réservation d'un SMS et reprise après plantage

- **Decision** : sous le verrou de transfert, une transaction `BEGIN IMMEDIATE` :
  1. passe les SMS `pending` dont l'échéance est atteinte à `expired` ;
  2. choisit le premier `pending` par `priority DESC, enqueued_at ASC, id ASC` ;
  3. le passe à `sending`.
  Au début de chaque passe (verrou tenu), tout SMS resté `sending` vient d'un processus mort
  pendant un transfert : il passe à `unknown` (cause « interrompu pendant le transfert »).
- **Rationale** : le verrou garantit qu'aucun autre transfert n'est actif, donc un `sending`
  orphelin est sûr à classer `unknown` (constitution III, SC-007). L'ordre est relu avant
  chaque SMS (FR-006 : `urgent` absolu, pris en compte dès le SMS suivant).
- **Alternatives** : réserver un lot au début de la passe (contredit la clarification sur
  `urgent`) ; bail avec expiration (inutile avec le verrou).

## R5 — Déroulement d'une passe et échecs de connexion

- **Decision** : la passe prend le verrou, choisit le téléphone (`--device`, `BSMS_DEVICE`,
  téléphone unique), ouvre **une** session MAP réutilisée pour tous les SMS, puis boucle
  réserver → envoyer → enregistrer jusqu'à file vide. Si l'ouverture de session échoue, seul
  le SMS en tête reçoit une tentative et la dernière erreur ; la passe s'arrête (code 4).
  `errRefused` → `rejected` ; `errUnknown` → `unknown` ; toute autre erreur de `Send` sur une
  session ouverte est traitée comme `unknown` (le transfert a pu partir).
- **Rationale** : conforme aux cas limites (« les SMS restants ne consomment pas de
  tentative ») et à FR-008. Une session par passe évite N connexions.
- **Délai** : `--timeout` (30 s) s'applique **à chaque étape** (ouverture de session, envoi d'un
  SMS) et non à la passe entière ; `poll --watch` n'a pas de délai global.

## R6 — Traitement continu (`queue poll --watch`)

- **Decision** : boucle : passe ; si file vide, relire la base toutes les 2 s ; si téléphone
  injoignable, attendre 1 s, 2 s, 4 s… plafonné à 30 s, remis à 1 s après un succès ou une
  nouvelle mise en file. Arrêt sur Ctrl-C/SIGTERM : hors transfert, sortie propre (code 0) ;
  pendant un transfert, le contexte est annulé et le SMS devient `unknown` (comportement de
  `send`). Ajouter `SIGTERM` à `fang.WithNotifySignal` (arrêt de service systemd).
- **Rationale** : un sondage toutes les 2 s d'une petite base locale est négligeable et bien
  plus simple que `inotify` sur un fichier WAL ; SC-006 (< 1 min) et le plafond de 30 s
  clarifié sont respectés.
- **Alternatives** : inotify (fragile avec WAL), socket de notification (serveur local, contraire
  à l'esprit « pas de port »).

## R7 — Journaux du traitement continu

- **Decision** : un événement = une ligne. Mode humain : `2026-12-31T09:30:00+11:00 envoyé #12
  (urgent)` sur stderr, coloré seulement sur terminal. `--json` : un objet par ligne sur stdout
  (contrat dans [contracts/json-output.md](./contracts/json-output.md)). Les journaux ne
  contiennent **ni numéro ni texte**, seulement l'identifiant (constitution II) ; les causes
  d'erreur sont des messages bsms qui n'en contiennent pas non plus.
- **Rationale** : clarification Q4 + constitution II ; `jq`/journald exploitent le JSON ligne.

## R8 — Codes de sortie de `queue poll`

- **Decision** : priorité décroissante : 2 usage ; 1 erreur de base ou de choix du téléphone ;
  3 si au moins un SMS est passé `unknown` pendant la passe ; 1 si au moins un `rejected` ;
  4 si des SMS restent en attente (téléphone injoignable) ; 0 sinon (y compris file vide ou SMS
  seulement expirés). `poll --watch` : 0 sur arrêt demandé, 1 sur erreur de base.
- **Rationale** : 0–3 gardent leur sens (constitution V) ; 4 est un ajout demandé par FR-014.

## R9 — Configuration

- **Decision** : variables d'environnement, comme `BSMS_DEVICE` : `BSMS_DB` (chemin de la base),
  `BSMS_RETENTION` (conservation de l'historique, durée Go ou `Nd`, défaut `30d`). Purge à
  chaque ouverture de la base, en une requête.
- **Rationale** : aucune nouvelle notion (pas de fichier de configuration) ; utilisable par un
  service systemd (`Environment=`).

## R10 — TTL et identifiants

- **Decision** : `--ttl` accepte une durée Go (`30m`, `2h`), `Nd` (jours) ou une date RFC 3339
  (`2026-12-31T18:00:00+11:00`) ; défaut 24 h ; échéance stockée en UTC (instant absolu,
  insensible aux changements d'heure). Identifiant : entier `INTEGER PRIMARY KEY` affiché
  `#12`, jamais réutilisé (`AUTOINCREMENT`).
- **Rationale** : simple à taper (`bsms queue cancel 12`), stable, ordonné.

## R11 — Schéma et migrations

- **Decision** : table `schema_version` + liste ordonnée de migrations SQL dans le code,
  appliquées dans une transaction à l'ouverture. Migration 1 : tables `queue` et `sms`, file
  `default` insérée.
- **Rationale** : constitution (« migration versionnée, sans perte ») ; la table `queue`
  matérialise FR-016 pour de futures files.
