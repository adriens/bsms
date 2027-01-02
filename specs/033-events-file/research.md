# Research: `events.file`

## R1. Écrire à l'insertion ou recopier depuis la table

- **Decision** : recopier depuis la table `event` après le commit, en suivant un curseur (`seq`).
- **Rationale** : l'événement n'existe qu'une fois commité (FR-002 du journal) ; écrire dans la
  transaction écrirait des lignes d'une transaction annulée. La table est déjà la source unique
  (SSE, `events --follow`, console). Le curseur donne le rattrapage (FR-005) gratuitement.
- **Alternatives** : écrire dans `insertEvent` (lignes fantômes en cas de rollback, pas de
  rattrapage) ; un seul écrivain dans `serve` (rien sans `serve`, contraire à FR-003).

## R2. Exclusion entre processus

- **Decision** : le vidage tourne dans une transaction d'écriture (`_txlock=immediate`) qui lit
  le curseur, écrit les lignes, avance le curseur, commit.
- **Rationale** : SQLite sérialise déjà les écrivains de tous les processus ; pas de verrou de
  fichier supplémentaire. Ordre des `seq` et exclusivité garantis (FR-004).
- **Alternatives** : `flock` sur le fichier (un verrou de plus, inopérant si le fichier est
  renommé).

## R3. Arrêt entre l'écriture du fichier et le commit du curseur

- **Decision** : avant d'écrire, lire la dernière ligne complète du fichier ; si son `seq` est
  supérieur au curseur, avancer le curseur jusque-là. Une dernière ligne incomplète (sans `\n`)
  est complétée par un `\n` avant d'écrire.
- **Rationale** : exactement une fois (SC-001) sans journal d'écriture. Après une rotation, le
  fichier est vide ou neuf : le curseur en base fait foi.
- **Alternatives** : accepter des doublons (les consommateurs dédoublonnent par `seq`) : plus
  simple, mais contraire à FR-004.

## R4. Une écriture par lot

- **Decision** : lots de 500 événements, un seul `write` en `O_APPEND` par lot, fichier rouvert
  à chaque vidage (suivi de logrotate, comme `inbox.file`).
- **Rationale** : pas de ligne mêlée ; le verrou d'écriture n'est tenu que le temps d'un lot
  (SC-004).

## R5. Échec et signalement

- **Decision** : l'erreur est gardée dans la ligne `events_file` ; à la première erreur d'une
  série, un événement `events_file_failed` (warn, cause sans chemin personnel : `homeless`)
  est enregistré et un message part sur stderr pour les commandes CLI. Le retour de l'écriture
  efface l'erreur. L'événement d'échec est lui-même écrit au retour de l'écriture.
- **Rationale** : pas de boucle (le vidage déclenché par l'enregistrement de l'échec est ignoré
  tant qu'un vidage est en cours dans le processus) ; un seul signalement par série (FR-007).

## R6. Événements effacés avant d'être écrits

- **Decision** : si `min(seq)` de la table dépasse curseur + 1, enregistrer
  `events_file_missed` (warn, `count` = nombre perdu), puis reprendre au plus ancien.
- **Rationale** : les `seq` sont continus (effacement par préfixe, R8 de la 012) ; l'écart est
  donc exactement le nombre perdu (FR-008).

## R7. Activation, changement de chemin, désactivation

- **Decision** : `config set events.file <chemin>` fixe le curseur au dernier `seq` actuel avec
  le chemin ; vider le réglage efface la ligne. Si le chemin de la ligne diffère du réglage
  (réglage changé autrement), le curseur repart du dernier `seq`.
- **Rationale** : pas d'historique rétroactif (US1 #4, FR-012).

## R8. Rattrapage sans activité

- **Decision** : `serve` lance un vidage toutes les 30 s s'il reste des événements après le
  curseur ou une erreur en cours.
- **Rationale** : SC-003 (< 1 min) sans surveiller le disque.
