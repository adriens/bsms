# Research: Envoi immédiat après mise en file

## R1 — Ordre mise en file / passe

- **Decision**: `enqueueAll` (transaction commitée) puis affichage de la mise en file, puis
  passe. La passe ne démarre qu'après le retour sans erreur de la mise en file.
- **Rationale**: FR-002 — la durabilité précède toute tentative ; une coupure ou un Ctrl+C
  laisse le SMS en attente ou dans l'état atteint par la passe (comportement de `queue poll`).
- **Alternatives**: envoyer d'abord puis enregistrer le résultat (perd la résilience) ; tout
  dans une transaction (bloquerait la base pendant le Bluetooth).

## R2 — Réutiliser la passe de `queue poll`

- **Decision**: extraire de `newQueuePollCmd` une méthode `(a *app) runPass(ctx, st, lockWait)`
  qui renvoie `(passSummary, error)` et gère l'affichage animé (terminal) ou brut ; `queue poll`
  (passe unique) et `send --queue` l'appellent. `--watch` reste propre à `queue poll`.
- **Rationale**: FR-001/FR-008 — mêmes règles, même affichage, même bilan, sans dupliquer.
- **Alternatives**: lancer `queue poll` en sous-processus (fragile, double ouverture de base) ;
  copier le code (divergence).

## R3 — Verrou de transfert et service concurrent

- **Decision**: nouveau champ `pass.lockWait`. S'il est > 0, `acquireTransferLock` reçoit un
  contexte limité à `lockWait` ; `errTransferBusy` sans annulation du contexte parent → la passe
  s'arrête sans erreur, `sum.busy = true`, `Pending` recompté ; `err()` renvoie « n SMS encore
  en attente : un autre transfert Bluetooth est en cours » (`errPending`, code 4). `send` passe
  `lockWait = --timeout` ; `queue poll` garde 0 (attente illimitée, inchangé).
- **Rationale**: FR-005/FR-007/SC-004 — le service tient le verrou pendant ses passes ; le SMS
  partira par cette passe ou la suivante. `claimNext` garantit qu'un SMS déjà pris par le
  service n'est pas repris (US3 scénario 2).
- **Alternatives**: attente illimitée (commande bloquée tant que le service travaille) ; ne pas
  prendre le verrou (double envoi possible, interdit).

## R4 — Code de sortie et erreurs de choix du téléphone

- **Decision**: code = `sum.err()` comme `queue poll` (clarification Q2) : 0, 4 (en attente,
  connexion impossible, verrou occupé), 1 (rejet), 3 (inconnu). Les erreurs de choix du
  téléphone (`pickErr` : aucun ou plusieurs téléphones) gardent leur message et leur code
  actuels (avec la consigne `--device`), le SMS restant en file. Une erreur de mise en file
  garde ses codes actuels et aucune passe n'a lieu.
- **Rationale**: cohérence avec `queue poll` ; ces messages expliquent déjà quoi faire.

## R5 — Sortie texte

- **Decision**: stdout : ligne de mise en file actuelle (inchangée), puis récapitulatif de la
  passe (tableau en terminal, ligne `file default : …` sinon). stderr : affichage animé. Si des
  SMS restent en attente (code 4), l'erreur est suivie de l'indication « le SMS reste en file :
  il partira à la prochaine passe (bsms queue poll, ou le service) ». Le rappel « urgent » n'est
  affiché qu'avec `--no-poll`.
- **Rationale**: FR-005, FR-008 ; la sortie `--no-poll` reste celle de la v0.5.0 (SC-003).

## R6 — Sortie JSON

- **Decision**: un seul document : celui de la v0.5.0 (`queued`, `sms` ou `group`+`sms`)
  complété d'un objet `poll` = bilan de passe (`passSummary`). En cas d'erreur de passe :
  `{"error", "code", "queued", "sms"[, "group"], "poll"}` via un type `queuedPollError`.
- **Rationale**: FR-009 ; objet `poll` imbriqué pour éviter la collision de `queue` entre SMS et
  bilan ; les scripts v0.5.0 lisant `queued`/`sms` continuent de fonctionner.

## R7 — `--no-poll`

- **Decision**: booléen ; sans `--queue` → `usagef("--no-poll n'a de sens qu'avec --queue")`
  (code 2). Avec `--queue`, aucune construction de passe ni accès au téléphone.
- **Rationale**: FR-004, SC-003.
