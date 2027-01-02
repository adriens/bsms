# Research: Historique SMS du téléphone

## R1. Lister le dossier « envoyés » en MAP

- **Decision**: la session garde son dossier courant (`folder string` au lieu de `inInbox`).
  `Sent(ctx, since, until, max)` passe dans `telecom/msg/sent` par `SetFolder("/telecom/msg/sent")`,
  et `Inbox` de même avec `inbox`, seulement si le dossier change. Les champs demandés sont
  `timestamp`, `recipient-address`, `recipient`, `type` et `size`, avec la même pagination par date
  (Android ne liste que les 100 plus récents). Le texte est lu par `Message(handle, false)`, et
  aucun marquage n'est fait (FR-010).
- **Rationale**: même mécanisme que la relève (#154), déjà éprouvé sur Android.
- **Alternatives considered**: `SetFolder("..")` puis `sent`, rejeté car plus fragile si une
  étape échoue. Le chemin absolu est à confirmer sur le vrai téléphone (quickstart, manuel). En
  repli, on remonte à la racine avec `/`, puis on descend dossier par dossier.

## R2. Où ranger les envoyés du téléphone

- **Decision**: une table `phone_sent` distincte, hors file.
- **Rationale**: les contraintes de `sms` (file, échéance, 1 à 3 parties) et ses déclencheurs
  de mesures ne conviennent pas. Une table distincte garantit par construction qu'aucun SMS du
  téléphone n'est renvoyé ni rejoué (III) ni compté dans `bsms_sms_finished_total` (FR-011).
  Les vues de reporting font l'union, comme elles le font déjà pour `inbox`.
- **Alternatives considered**: colonne `origin` dans `sms`, rejetée (voir Complexity Tracking
  du plan).

## R3. Rapprochement avec les SMS envoyés par bsms (FR-004)

- **Decision**: un envoyé du téléphone est rapproché du SMS bsms qui remplit toutes ces conditions :
  - état `sent` ou `unknown` : un `unknown` retrouvé dans « envoyés » est bien parti, mais son état
    n'est pas changé ici ;
  - même numéro normalisé et même texte ;
  - `finished_at` à 10 minutes ou moins de l'envoi ;
  - pas encore rapproché (absent de `phone_seen.sms_id`).

  S'il y en a plusieurs, le plus proche en date est retenu. La poignée est alors tracée dans
  `phone_seen` avec `sms_id`, et rien n'est ajouté.
- **Rationale**: règle de la spec. Un SMS bsms n'est rapproché qu'une fois, donc deux envois
  identiques rapprochés ne donnent qu'un rapprochement, et l'autre envoi est rangé comme SMS du téléphone.

## R4. Reçus importés (US1)

- **Decision**: les reçus importés passent par le chemin de rangement existant (`inbox`,
  `inbox_seen`, empreinte, contact, marquage `stop_request`) avec `imported = true`. Dans ce cas :
  - `read_at` vaut l'heure de l'import ;
  - pas d'événement `sms_received`, pas de `meshRoute`, pas d'`inbox.file` ;
  - pas d'application STOP (`stop_applied_at` reste NULL) ;
  - `imported = 1`.

  Le déclencheur `inbox_received_total` ignore les importés, pour éviter un pic sur les taux.
- **Rationale**: un seul chemin de rangement, donc les doublons avec la relève (empreinte,
  `inbox_seen`) sont gérés de la même façon.

## R5. Lots, progression, reprise (FR-005)

> Note d'implémentation : l'import réutilise `fetcher` (mode `imported`, sans plafond de nombre ni de durée) plutôt qu'un parcours dédié du plus récent au plus ancien. La reprise vient des tables `inbox_seen` et `phone_seen` ; la progression est affichée tous les 100 SMS rangés.

- **Decision**: un lot est une page de listage (100 au plus), d'un dossier, rangée en une
  transaction. L'import parcourt les reçus puis les envoyés, du plus récent jusqu'à `--since`
  (`all` = sans borne). Une ligne de progression par lot s'affiche sur la sortie d'erreur, en mode
  humain seulement. La reprise ne demande rien de plus : à la relance, les poignées déjà tracées
  sont sautées sans téléchargement. Comme on avance du plus récent au plus ancien, un arrêt
  ne laisse jamais de trou.
- **Rationale**: pas de table de points de reprise (« pas d'usine à gaz »). Lister 5 000 SMS,
  c'est 50 listages, ce qui reste peu.
- **Alternatives considered**: curseur persistant, rejeté car il n'apporte rien par rapport aux traces.

## R6. Garde-fous de l'import

- **Decision**:
  - refus quand `serve` tourne, avec le même contrôle que `inbox fetch` (code 1) ;
  - refus sur une base de démo (code 1) ;
  - appareil choisi comme pour `inbox fetch` (`--device`, appareil par défaut) ;
  - pas de bornes 200 SMS / 60 s, qui protègent l'envoi dans `serve` ;
  - Ctrl-C ou téléphone hors de portée : arrêt propre, lots terminés conservés, code 1 avec
    « relancez pour reprendre ».
- **Rationale**: spec, cas limites.

## R7. Synchro continue des envoyés dans `serve` (US2)

- **Decision**: `fetcher.run` traite le dossier « envoyés » après les reçus, avec la même
  logique de pagination, de plancher (`inbox.since`, puis dernier envoyé vu) et de verrou de transfert.
  Les bornes 200 / 60 s sont partagées entre les deux dossiers, avec `StoppedEarly` si elles sont
  atteintes. Pour chaque SMS neuf :
  - rapprochement d'abord (R3) ;
  - sinon rangement dans `phone_sent` : un envoi récent (dans `inbox.live_window`) produit un événement
    `phone_sent` (info, sans numéro ni texte), et un envoi ancien n'est que compté ;
  - en fin de relève, `phone_sent_late` (info, `count`, `cause` avec l'âge du plus ancien) est émis
    s'il y a eu au moins un envoi ancien.
- **Rationale**: symétrie avec les reçus (#170). Des événements distincts évitent de
  changer le sens de `sms_received` et `inbox_late`.

## R8. Destinataires multiples, MMS, SMS longs

- **Decision**:
  - `recipient-address` est découpé sur `;` et `,` : un rangement par destinataire, même poignée,
    clé `(device, handle, number)` ;
  - les types autres que `sms-gsm`/`sms-cdma` et les textes vides sont ignorés et comptés (`skipped`) ;
  - encodage et nombre de parties sont calculés pour information, sans limite de parties.

## R9. Origine et dates (US3, FR-008/009)

- **Decision**:
  - `fact_message` : la branche `phone_sent` a `direction = 'out'`, `state = 'sent'`,
    `origin = 'phone'` et `at_utc` égal à la date réelle. La nouvelle colonne `taken_utc` donne la date
    de prise en charge : `fetched_at` pour les reçus, `enqueued_at` pour bsms, `taken_at` pour le
    téléphone. La nouvelle colonne `sender` vaut `bsms` ou `phone` pour les envoyés et `NULL` pour les
    reçus. La colonne `imported` est aussi ajoutée.
  - `dim_correspondent` inclut les numéros de `phone_sent`.
  - `agg_message_minute` a une branche téléphone avec `origin = 'phone'`.
  - `queue history --origin` accepte `bsms` (défaut), `phone` ou `all`. Les SMS du téléphone
    n'ont pas de file : le filtre `--queue` ne s'applique pas à eux.
  - JSON : `origin`, `finished_at` (date réelle) et `taken_at` pour chaque entrée.
- **Rationale**: il n'existe pas d'export CSV de l'historique. Le « CSV » de la spec est couvert
  par les vues de reporting, exportables par l'outil SQL de l'utilisateur.

## R10. Mesures (FR-011)

- **Decision**: nouveau compteur `bsms.phone.sent` (`bsms_phone_sent_total`), incrémenté par un
  déclencheur sur `phone_sent` quand `imported = 0`. `bsms_sms_finished_total` est inchangé par
  construction (R2).
