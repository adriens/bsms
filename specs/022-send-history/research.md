# Research: Tout envoi passe par la file

## R1 — Chemin unique de `send`

- **Decision**: dans `RunE`, `queued := !dryRun` (l'option `--queue` reste lue, pour l'erreur
  `--queue` + `--dry-run`) ; la branche `case queued` existante (`enqueueAll`, `printQueued`,
  `pollQueued`) devient le seul chemin d'envoi.
- **Rationale**: réutilise la passe, le suivi de `serve`, les codes et le JSON déjà testés ;
  principe VI.
- **Alternatives considered**: enregistrer l'envoi direct en historique sans file (première
  version de la spec) : écartée par l'utilisateur ; deux chemins à maintenir.

## R2 — Options

- **Decision**: supprimer les refus « --ttl / --priority / --no-poll n'a de sens qu'avec --queue » ;
  les remplacer par un refus de ces options avec `--dry-run` (« --dry-run n'envoie rien : --X
  sans effet », code 2), comme `--queue` + `--dry-run`. Aide des options sans « (avec --queue) ».
- **Rationale**: une option sans effet doit être signalée (V) ; un essai à blanc ne met rien en
  file.

## R3 — Sans argument

- **Decision**: `Args` passe à `RangeArgs(0, 2)`. Au début de `RunE`, sans argument :
  stdin terminal → `usagef("destinataire manquant : bsms send <destinataire> \"texte\", ou bsms send \"texte\" pour t'envoyer un SMS")` ;
  sinon `selfTarget` lit `phone.number` (même `withExistingStore`, même `selfHint` si absent) et
  `args = []string{self}` ; `readText` lit alors l'entrée standard. La ligne `→ à toi-même`
  s'affiche comme en 021.
- **Rationale**: homogène avec la forme courte ; remplace le message anglais de cobra.
- **Alternatives considered**: `bsms send -` pour soi : ambigu avec « - » = entrée standard.

## R4 — Priorité, échéance, origine

- **Decision**: défaut `low` et TTL 24 h (valeurs actuelles des options) ; origine `cli`
  (source par défaut du store), aucun changement.

## R5 — Code mort

- **Decision**: supprimer l'envoi direct de `send` (session, `Send`, sortie « accepté… » et JSON
  `result`), `sendGroup`, et les types `sendError`, `sendDetails`, `groupReport`, `groupResult`,
  `groupSendError` et leur rendu dans `output.go` s'ils n'ont plus d'usage (vérifié par `go vet` /
  compilation). `a.pick` et `a.openSession` restent (passe, check, inbox, setup).
- **Rationale**: un seul format de sortie (Q2).

## R6 — Tests

- **Decision**: adapter les attentes des tests qui envoient sans `--queue` : sortie de
  `printQueued` puis de la passe, JSON `queued`/`sms`/`poll`, codes de la passe ; le faux
  téléphone reçoit toujours l'envoi (`f.sent`). Ajouter : SMS en base et événements `cli` après
  un `send` simple ; téléphone injoignable → code 4 et SMS en attente ; options sans `--queue` ;
  pipe sans destinataire (avec/sans `phone.number`) ; 0 argument au terminal.
- **Rationale**: IV ; couvre FR-001 à FR-012.

## R7 — Base de démo

- **Decision**: inchangé par rapport à `send --queue` : mise en file permise, la passe refuse
  (`errDemoStore`). Le README est corrigé (il distinguait `send` et `send --queue --no-poll`).
