# Research: Vider la file et effacer un SMS

## R1 — Noms des commandes

- **Decision**: `bsms queue purge [--all] [--force]` et `bsms queue delete <id>... [--force]`.
- **Rationale**: verbes courts, cohérents avec `cancel`, `replay` ; « purge » = vider en masse,
  « delete » = effacer par numéro. `--all` élargit à l'historique et la DLQ (FR-008).
- **Alternatives considered**: `queue clear` (ambigu avec l'affichage) ; `queue rm` (moins
  explicite en français d'usage) ; `--history` au lieu de `--all` (ne dit pas qu'il inclut la DLQ).

## R2 — Atomicité face à une passe (FR-004, FR-012)

- **Decision**: chaque suppression est un `DELETE … WHERE queue = ? AND state IN (…) RETURNING
  id, state, priority`, l'état `sending` n'étant jamais dans la liste. `claimNext` passe un SMS de
  `pending` à `sending` dans une seule instruction `UPDATE` ; SQLite sérialise les écritures
  (`_txlock=immediate`, `busy_timeout` 5 s) : soit le `DELETE` passe avant et la passe ne trouve
  plus le SMS, soit la réservation passe avant et le `DELETE` l'ignore.
- **Rationale**: aucun verrou applicatif ; `finish` ne met à jour que `sending`, donc un SMS
  supprimé ne réapparaît jamais.
- **Alternatives considered**: prendre le verrou de transfert Bluetooth : bloquerait le vidage
  pendant tout un `--watch` ; passer par l'état `cancelled` puis supprimer : inutile.

## R3 — Ne retirer que ce qui a été annoncé (cas limite)

- **Decision**: `purgeTargets` lit, en une transaction de lecture, le numéro maximal de la file
  et les nombres par état et priorité ; `purgeQueue(maxID, all)` ajoute `AND id <= maxID`. Les
  nombres affichés après coup sont ceux réellement supprimés (`RETURNING`) ; un SMS mis en file
  pendant la confirmation (numéro supérieur, y compris un rejeu) reste, et la commande indique
  combien de SMS restent en attente.
- **Rationale**: les numéros sont croissants (`AUTOINCREMENT`) ; une seule borne au lieu d'une
  liste de numéros.
- **Alternatives considered**: liste explicite des numéros (`IN (…)`) : requête de taille
  variable pour le même résultat.

## R4 — Effacement réel du contenu

- **Decision**: ajouter `_pragma=secure_delete(1)` au DSN (SQLite remplit de zéros les pages
  libérées) et lancer `PRAGMA wal_checkpoint(TRUNCATE)` après une suppression réussie (sans
  échec si une autre connexion empêche le checkpoint).
- **Rationale**: « effacer définitivement » un SMS qui contient numéro et texte (principe II) ;
  coût négligeable pour une base de quelques milliers de lignes ; bénéficie aussi à la purge
  automatique existante.
- **Alternatives considered**: `VACUUM` : réécrit toute la base, plus lent, et pas nécessaire ;
  ne rien faire : le texte resterait lisible dans le fichier.

## R5 — Confirmation

- **Decision**: reprise du patron de l'envoi à un groupe. Si rien n'est visé : message, code 0,
  sans question ni `--force`. Sinon, sans `--force` : `--json` ou `!interactive(stdin, stderr)`
  → erreur d'usage (code 2) « … : ajoute --force » ; dans un terminal, `newPrompter` pose la
  question sur stderr, `[o/N]`, seuls `o`/`oui` acceptent. Refus, fin d'entrée ou Ctrl+C →
  erreur « vidage annulé, rien n'est effacé » / « effacement annulé, rien n'est effacé »
  (code 1, comme le refus d'un envoi à un groupe). `delete` ne demande que si un SMS visé est en
  attente (clarification Q2) ; la question liste les `#n` en attente.
- **Rationale**: un seul comportement à connaître ; FR-002, FR-003, FR-006.
- **Alternatives considered**: code 0 sur refus : un script ne verrait pas que rien n'a été fait.

## R6 — Plusieurs numéros, échecs partiels (FR-007)

- **Decision**: numéros analysés par `parseID` (erreur d'usage si l'un est invalide, rien
  n'est fait), dédoublonnés en gardant l'ordre. Lecture préalable de chacun : introuvable →
  échec `#n introuvable` (même message que `cancel`), `sending` → échec « #n en cours d'envoi :
  attends la fin de l'envoi ». Confirmation éventuelle, puis `DELETE … WHERE id = ? AND queue = ?
  AND state <> 'sending'` pour chaque numéro restant dans une transaction ; un SMS réservé
  entre-temps devient un échec « en cours d'envoi ». Résultat : liste des effacés, puis une
  erreur par échec sur stderr ; code 1 s'il y a au moins un échec (`deleteError`).
- **Rationale**: même message et même code que `queue cancel` pour un numéro unique ; chaque
  numéro valide est traité.
- **Alternatives considered**: tout ou rien : contredit FR-007.

## R7 — Rejeu (FR-010)

- **Decision**: rien à coder : `replay_of` et `replayed_as` sont `REFERENCES sms(id) ON DELETE
  SET NULL` et `foreign_keys(1)` est actif ; un test le vérifie.
- **Rationale**: le SMS rejoué perd seulement son lien vers l'original effacé.
