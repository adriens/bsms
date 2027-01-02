# Research: Sauvegardes programmées et copie à chaque nouvelle version

## R1. Analyse des expressions cron : bibliothèque standard

- **Decision** : un petit analyseur maison (`cron.go`) : 5 champs (minute 0–59, heure 0–23, jour
  du mois 1–31, mois 1–12, jour de la semaine 0–7 avec 0 et 7 = dimanche) ; syntaxe `*`, `n`,
  `a-b`, `*/n`, `a-b/n` et listes séparées par des virgules ; raccourcis `@hourly`, `@daily`,
  `@weekly` ; `off`. Quand le jour du mois **et** le jour de la semaine sont restreints, un jour
  convient s'il satisfait l'un **ou** l'autre (règle cron classique).
- **Rationale** : la constitution (V) préfère la bibliothèque standard ; le besoin se limite à
  « quel est le dernier créneau avant maintenant ? », soit une centaine de lignes testables par
  table.
- **Alternatives considered** : `github.com/robfig/cron/v3` (fiable, mais ajoute un ordonnanceur
  entier et une dépendance pour une seule fonction) ; une simple durée (`3h`) : rejetée, parce
  que l'utilisateur a demandé une expression cron et qu'une durée ne permet pas « à 2 h du
  matin ».

## R2. Dernier créneau prévu (`prev`) plutôt qu'un minuteur par créneau

- **Decision** : `serve` vérifie **chaque minute** (et dès son démarrage) : si la plus récente
  copie du dossier est antérieure au dernier créneau prévu `prev(maintenant)`, il fait une copie.
  `prev` remonte le temps en heure locale, en sautant d'un mois, d'un jour ou d'une heure entière
  quand le champ ne correspond pas ; recherche bornée à 5 ans (expressions comme `0 0 29 2 *`).
- **Rationale** : une seule règle couvre le créneau normal (FR-011), le rattrapage au démarrage et
  au réveil (FR-016, une seule copie quel que soit le nombre de créneaux manqués), le changement
  de réglage sans redémarrage (FR-012, relu à chaque vérification) et le changement d'heure
  (au plus une copie). Les dates sont comparées sans l'horloge monotone (`Round(0)`), qui
  s'arrête pendant la veille.
- **Alternatives considered** : un `time.Timer` réglé sur le créneau suivant (se décale pendant la
  veille, doit être réarmé à chaque changement de réglage) ; écouter `PrepareForSleep` de logind
  (D-Bus en plus, inutile avec la vérification à la minute).

## R3. Copie sans bloquer les envois

- **Decision** : la copie programmée passe par une connexion SQLite **dédiée et en lecture
  seule**, ouverte le temps de `VACUUM INTO`, puis la rotation habituelle.
- **Rationale** : le store de `serve` n'a qu'une connexion (`SetMaxOpenConns(1)`) : un `VACUUM
  INTO` dessus bloquerait les envois pendant la copie (SC-004). En WAL, une lecture n'empêche
  pas les écritures d'un autre connexion ; la copie reste cohérente.
- **Alternatives considered** : le store partagé (bloque la file le temps de la copie) ; copier
  le fichier (incohérent pendant une écriture, et le `-wal` serait oublié).

## R4. Détection d'une nouvelle version

- **Decision** : la version courante est `currentBuild().Version` (numéro de goreleaser ou de
  `go install`) ; elle est gardée dans la table `setting` sous un nom interne `bsms.version`, hors
  de `knownSettings` (comme `demo`), donc ni lisible ni réglable par `bsms config`. Une version
  `dev` n'est ni comparée ni enregistrée (FR-006).
- **Rationale** : aucune migration de schéma ; la table `setting` existe depuis longtemps.
- **Premier passage** : les versions jusqu'à 0.42 n'enregistrent rien. Une base existante
  (schéma > 0) sans `bsms.version` est donc traitée comme venant d'une version **inconnue** : la
  première version qui embarque la 029 fait une copie de version. Une base neuve (schéma 0) ne
  fait pas de copie et enregistre la version.

## R5. Une seule copie de version, même à plusieurs processus

- **Decision** : la vérification de version prend un verrou `flock` (`acquireLock`, déjà utilisé
  pour les transferts) `<base>-version.lock` à côté de la base, comme ses `-wal` et `-shm` (le
  dossier des sauvegardes peut être justement ce qui échoue), **relit** la version
  enregistrée une fois le verrou pris, fait la copie, migre, enregistre la nouvelle version, puis
  relâche. Attente du verrou bornée à 30 s.
- **Rationale** : FR-007 ; le second processus trouve la nouvelle version déjà enregistrée et
  ne copie pas.
- **Alternatives considered** : une transaction SQLite (`VACUUM INTO` est refusé dans une
  transaction).

## R6. Une seule copie par ouverture, avant toute écriture

- **Decision** : dans `migrate()`, la copie de version est faite **avant** la migration, à la
  place de la copie d'avant migration quand les deux s'appliquent (FR-005). La copie d'avant
  fusion (`.avant-fusion-…`, ancienne migration 7) reste prioritaire : si elle a lieu, elle vaut
  copie de version. Si la copie échoue, `openStore` échoue, sans rien écrire (FR-004), avec un
  message qui dit quoi faire (place disque, droits du dossier, `XDG_DATA_HOME`).
- Une copie de version réussie est journalisée (`backup_done`) une fois le store ouvert.

## R7. Noms des copies et rotation

- **Decision** : le suffixe existant `-<tag>` porte la nature de la copie :

  | Nature | Tag | Rotation |
  |---|---|---|
  | manuelle (`bsms backup`) | aucun | `backup.keep` |
  | programmée | `auto` | `backup.keep` |
  | avant restauration | `avant-restauration` | `backup.keep` (inchangé) |
  | de version | `version-<ancienne>-vers-<nouvelle>` | 5 plus récentes |
  | avant migration | `avant-migration` | 5 plus récentes |

  Les numéros de version sont mis en minuscules et tout caractère hors `[a-z0-9]` devient `-`
  (`0.42.0` → `0-42-0`), pour rester dans le motif existant `[a-z0-9-]+`. Version inconnue :
  `inconnue`.
- **Rationale** : les copies restent listées par `listBackups`, triées par date, restaurables
  par `bsms restore` sans changement ; les copies protégées ont leur propre rotation (FR-017,
  clarification : 5).

## R8. Défaut de `backup.keep`

- **Decision** : `defaultBackupKeep` passe de 10 à 56 (FR-020). Une valeur réglée est gardée telle
  quelle (elle est stockée). `bsms_backup_keep` publie 56 par défaut.
- **Conséquence** : `bsms_backup_files` compte toutes les copies, protégées comprises ; la règle
  d'alerte « rotation en panne » devient `bsms_backup_files > bsms_backup_keep + 5` (README et
  `docs/supervision.md`).

## R9. Événements et journaux

- **Decision** : copie programmée réussie → `backup_done` (existant : fichier et taille, source
  `serve`) ; échec → nouvel événement `backup_failed` (niveau erreur, cause sans chemin
  personnel ni donnée de SMS) et un avertissement dans les logs de `serve`. Pas de nouvelle
  mesure : `/metrics` et le tableau de bord lisent déjà le dossier des sauvegardes (FR-019).

## R10. Démo et tests

- **Decision** : ni copie programmée ni copie de version pour une base de démo (`st.demo`),
  sinon `bsms demo` écrirait dans le vrai dossier des sauvegardes. Les tests règlent
  `XDG_DATA_HOME` sur un dossier temporaire, fixent `version` et l'horloge, et raccourcissent la
  période de vérification (variable de paquet, comme `cleanupEvery`).
