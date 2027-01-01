# Research: Setup guidé jusqu'au bout

## R1 — Numéro proposé puis enregistré

- **Decision**: `askNumber` ne s'arrête plus quand le téléphone donne son numéro. Ordre :
  réglage présent → rien ; numéro du téléphone (`phoneIdentity.number`) valide selon
  `normalizeContactNumber(n, country)` → « Numéro de ce téléphone : <numéro>. Le garder ? [O/n] »
  (`confirm`, défaut oui) ; sinon ou « n » → `askValid` « Numéro de ce téléphone (Entrée pour
  passer) : », qui repose la question avec la raison tant que la saisie est invalide. Entrée vide →
  `numberSkipped`, avertissement dans le rapport. Enregistrement par `save` (même normalisation
  que `bsms config set`). Toujours après `askCountry` (déjà le cas dans `run`).
- **Rationale**: corrige la cause constatée (numéro connu jamais enregistré) avec le minimum de
  changement ; réutilise `confirm`/`askValid`, donc la réponse en une touche et Ctrl+C.
- **Alternatives considered**: enregistrer sans demander (écriture surprise dans la
  configuration, refusé en 019) ; rendre la saisie obligatoire (bloque un setup par ailleurs
  complet).

## R2 — Envoi du SMS de test

- **Decision**: après le rapport d'un setup complet, en terminal, hors `--json`, numéro réglé :
  `confirm("Envoyer un SMS de test à <numéro> ? [O/n] ", true)`. Envoi par `a.openSession` +
  `s.Send(number, "Test appairage bsms")` dans un délai `--timeout`, comme `bsms send` direct.
  `errUnknown` → avertissement « résultat inconnu, pas de nouvel essai » ; `errRefused` ou autre →
  avertissement avec la cause ; succès → « ✓ SMS de test accepté par le téléphone ». Le numéro est
  affiché via `a.show()` (masqué avec `--mask`).
- **Rationale**: même chemin et mêmes garanties que `bsms send` (constitution III), sans file ni
  historique (FR-013).
- **Alternatives considered**: `send --queue` (crée un historique et dépend de serve) ; exécuter
  le binaire `bsms send` (sous-processus inutile).

## R3 — Reconnaître le SMS reçu sans rien modifier

- **Decision**: `findTestSMS` ouvre une session (via `openSession`, donc le verrou), liste
  `s.Inbox(since, 0, 100)` avec `since = envoi − 2 min` (décalage d'horloge du téléphone),
  garde les entrées SMS dont l'émetteur, normalisé, égale `phone.number`, puis lit leur texte avec
  `s.Message(handle, !e.Read)` (qui remet non lu) et compare à « Test appairage bsms ». Rien n'est
  écrit en base (ni `insertReceived` ni `markInboxSeen`) ; la relève habituelle le traitera si
  `inbox.enabled`. Fonctionne donc même réception désactivée, sans toucher au réglage.
- **Rationale**: FR-009/FR-013 ; la remise à non lu existe déjà (R2 de la relève).
- **Alternatives considered**: `fetcher.run` (écrit en base, refuse si réception désactivée) ;
  comparer seulement l'émetteur et l'heure (faux positif si l'utilisateur s'est écrit juste avant).

## R4 — Attente de la réception

- **Decision**: consultation toutes les 5 s pendant au plus 60 s (`testSMSWait`, `testSMSEvery`),
  session ouverte puis refermée à chaque fois pour libérer le verrou de transfert ; une
  consultation en échec (verrou occupé, téléphone lent) est ignorée jusqu'à la fin du délai.
  Réussite → « ✓ Réception du SMS de test (N s) » ; échec → « ! Réception du SMS de test : non
  retrouvé en 60 s ; vérifie le téléphone, puis bsms inbox fetch ». Ctrl+C arrête l'attente.
- **Rationale**: SC-003 (≤ 90 s avec l'envoi) ; serve peut envoyer ou relever entre deux
  consultations (principe VI).
- **Alternatives considered**: une session gardée 60 s (bloque la file de serve) ; attente sans
  limite.

## R5 — Animation des étapes

- **Decision**: ajouter à `liveStatus` une phase `phaseStep` avec `Label` (texte fixe, jamais une
  donnée personnelle) rendue « <label>  <durée> ». `setupRun.busy(label, fn)` : si
  `r.ask != nil && liveEnabled(a.stderr, json, false)`, lance `newLiveDisplay(a.stderr, liveInterval)`,
  `Set(phaseStep)`, exécute `fn`, puis `Stop()` (efface la ligne) ; sinon affiche le libellé seul
  comme aujourd'hui (terminal) ou rien (hors terminal). Enveloppe : `state` (« Vérification de
  l'installation… »), connexion, `testAccess`, `readNetwork`, `waitConnected`, allumage, envoi et
  attente du SMS de test. Jamais autour d'une question : `busy` ne contient que des appels
  Bluetooth. Les sorties `--verbose` passent par l'indicateur (`liveDisplay` est un `io.Writer`).
- **Rationale**: même rendu que `queue poll` (cohérence), aucun code d'animation nouveau ;
  FR-015/FR-016.
- **Alternatives considered**: bibliothèque de spinner (dépendance inutile) ; afficher les
  vérifications une à une avec délai artificiel (ralentit sans information, écarté dans la spec).

## R6 — Ordre de la sortie finale

- **Decision**: scinder `writeSetup` en `writeSetup` (vérifications, avertissement « numéro non
  réglé », « Installation terminée. ») et `writeSetupNext` (suggestions). Le SMS de test se place
  entre les deux ; si le test a été accepté par le téléphone, la suggestion `bsms send …` est
  omise, sinon elle reste (FR-012). Hors terminal et en JSON, sortie identique à aujourd'hui.
- **Rationale**: la question suit immédiatement « Installation terminée. », les suggestions
  restent la dernière chose lue.
- **Alternatives considered**: test avant le rapport (l'utilisateur ne sait pas encore que
  l'installation est complète).
