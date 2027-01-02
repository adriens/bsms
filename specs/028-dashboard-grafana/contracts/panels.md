# Contrat des panneaux

`P` = libellé de la période (« 5 min », « 15 min », « 1 h », « 6 h », « 24 h », « 7 j »).
Écart : valeur − période précédente de même durée ; « — » si la période précédente commence
avant l'historique (`RetainedSince` ou première donnée). Niveaux : `ok`, `alert`, `off`.

## Rangée « Envoi »

| ID | Titre | Valeur | Courbe | Alerte | Infobulle |
|---|---|---|---|---|---|
| `sent` | Envoyés · P | SMS passés à `sent` dans la période | oui | non | SMS acceptés par le téléphone pendant la période. « Envoyé » ne veut pas dire « livré » : l'accusé de réception n'est pas suivi. Ne comptent pas : SMS en file, annulés, rejetés. |
| `rejected` | Rejetés · P | SMS passés à `rejected` | oui | non (neutre) | SMS refusés par le téléphone ou l'opérateur pendant la période ; ils sont en DLQ et peuvent être rejoués. Ne comptent pas : résultats inconnus, expirés. |
| `unknown` | Résultat inconnu · P | SMS passés à `unknown` | oui | ≥ 1 | SMS dont le téléphone n'a pas confirmé l'envoi (coupure pendant l'envoi). Jamais relancés automatiquement : vérifier sur le téléphone avant de les rejouer. |
| `expired` | Expirés · P | SMS passés à `expired` | oui | non | SMS dont l'échéance est passée avant l'envoi (file bloquée, téléphone injoignable). Ne comptent pas : annulés. |

Les quatre décomptes égalent `finished` du JSON, `bsms queue` et `/metrics` pour la même
période (SC-005).

## Rangée « Activité »

Série temporelle (pas un panneau chiffré) : courbes envoyés (vert), échecs = rejetés +
inconnus (rouge), expirés (ambre), remplissage 0,15, légende. Intervalles de R4, graduations
en heure locale. Zone de survol/focus par intervalle : `<title>` « 14:05 — envoyés 3, échecs
0, expirés 1 ». Vide : « aucune activité sur la période ». Tableau `sr-only` conservé.

## Rangée « File et événements »

| ID | Titre | Valeur | Courbe | Alerte | Infobulle |
|---|---|---|---|---|---|
| `queue` | File en attente | `pending + sending` actuels, jauge | oui (R5, violet) | non | SMS mis en file et pas encore envoyés, maintenant (en attente ou en cours). La courbe montre leur nombre à la fin de chaque intervalle de la période. Ne comptent pas : SMS en DLQ. |
| `dlq` | DLQ | SMS en DLQ actuels, jauge | non | ≥ 1 | SMS en échec définitif (rejetés, inconnus, expirés) gardés pour examen ou rejeu (`bsms queue dlq`). Ne comptent pas : SMS annulés. |

Puis la file (100 premiers, ordre d'envoi réel, total) et les 50 derniers événements (010).

## Rangée « Réception »

| ID | Titre | Valeur | Courbe | Alerte | Infobulle |
|---|---|---|---|---|---|
| `received` | Reçus · P | SMS reçus (`received_at`) dans la période | oui | non ; `off` si désactivée → « réception désactivée » | SMS arrivés sur le téléphone pendant la période et déjà relevés par bsms. Ne comptent pas : SMS envoyés, SMS encore seulement sur le téléphone (prochaine relève). |

## Rangée « Téléphone » (valeurs actuelles, sans courbe ni écart)

| ID | Titre | Valeur | Alerte | Infobulle |
|---|---|---|---|---|
| `sender` | Envoi | actif / en pause / en attente / injoignable / désactivé ; note « nouvel essai dans 2 min » | injoignable | État de l'envoi par `serve` : actif (connexion ou envoi en cours), en pause (délai entre deux envois), en attente (aucun SMS à envoyer), injoignable (Bluetooth coupé, hors de portée ; nouvel essai automatique), désactivé (`serve --no-poll`). |
| `signal` | Signal | 0 à 4 barres, ou « inconnu » ; note « lu à 14:02 » | non | Force du signal mobile lue sur le téléphone (HFP), en 4 barres. « inconnu » si jamais lue ou lecture désactivée. |
| `battery` | Batterie | « 78 % » ou « inconnu » | < `network.battery_low` | Charge du téléphone lue en Bluetooth. Alerte sous le seuil `network.battery_low`. |
| `roaming` | Itinérance | oui / non / inconnu | non | Le téléphone est-il sur un réseau étranger (coûts d'envoi possibles). L'opérateur n'est jamais affiché. |

Phases `live.go` → `sender` (et `bsms.sender.phase` de `/metrics`) : connecting/sending → actif (`active`),
pausing → en pause (`paused`), waiting → en attente (`waiting`), retrying → injoignable
(`unreachable`), disabled/stopping → désactivé (`off`).

## Rangée « Stockage » (valeurs actuelles)

| ID | Titre | Valeur | Alerte | Infobulle |
|---|---|---|---|---|
| `db` | Base | taille (« 1,2 Mo ») | non | Taille de la base SQLite (SMS, reçus, journal, carnet), WAL compris. |
| `backups` | Sauvegardes | nombre et volume (« 7 · 8,4 Mo ») | non | Sauvegardes présentes dans le dossier de `bsms backup`. |
| `backup-age` | Dernière sauvegarde | « il y a 3 h » ou « aucune sauvegarde » | aucune, ou > 48 h ; note « lancer bsms backup » | Âge de la plus récente sauvegarde. Alerte au-delà de 48 h (deux sauvegardes quotidiennes manquées). |

## Règles communes

- Titre chiffré = « Nom · P » ; valeurs actuelles sans période.
- Infobulle : icône « ⓘ » focalisable + `title` ; textes ci-dessus, mot pour mot (FR-008).
- Aucune donnée personnelle (FR-002).
