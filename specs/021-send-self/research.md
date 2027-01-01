# Research: Envoi à soi-même

## R1 — Où appliquer la règle

- **Decision**: au début de `RunE` de `send`, avant `readText` : si la forme courte s'applique,
  `args` devient `[phone.number, texte]` et un drapeau `self` est posé. Tout le reste (validation
  du numéro, opt-out, file, essai à blanc, JSON, historique) passe par le chemin existant.
- **Rationale**: FR-004 exige des effets identiques à un envoi au numéro tapé ; réécrire les
  arguments le garantit sans dupliquer de code.
- **Alternatives considered**: une branche dédiée dans `prepareRecipients` (doublerait le chemin
  texte/stdin) ; un alias réservé `moi` (option C, écartée par l'utilisateur).

## R2 — Conditions exactes (FR-001)

- **Decision**: `len(args) == 1`, stdin au terminal, `!isNumberLike(args[0])`, puis, dans la base
  existante (`withExistingStore`, jamais créée) : `args[0]` n'est ni contact ni groupe
  (`findContact` puis groupe, via la même clé `aliasKey`) et `phone.number` est réglé
  (`getSetting`). Sans base : ni alias ni réglage → pas de forme courte.
- **Rationale**: un alias connu reste prioritaire (constitution III) ; stdin redirigé garde
  `uptime | bsms send alias` ; « - » exige deux arguments donc n'est jamais concerné.
- **Alternatives considered**: refuser les arguments proches d'un alias (suggestions) : rejeté,
  un texte court comme « test » serait bloqué par un alias « tess » ; choix A de l'utilisateur.

## R3 — Terminal simulable

- **Decision**: `readText` et la règle utilisent une variable `stdinTerminal = isTerminal`,
  remplacée dans les tests.
- **Rationale**: `isTerminal` exige un `*os.File` ; sans cela la forme courte est intestable
  (constitution IV).

## R4 — Ligne d'annonce (FR-003)

- **Decision**: hors `--json`, avant l'envoi (ou la mise en file, ou l'essai à blanc), sur stderr :
  `→ à toi-même (<numéro>)`, numéro passé par `formatNumber` puis `a.show().number`.
- **Rationale**: principe III (numéro affiché) ; stderr garde stdout pour le résultat et le
  bMessage de `--dry-run`.

## R5 — Sans `phone.number` (FR-005)

- **Decision**: quand l'argument unique n'est ni numéro ni alias, au terminal, sans
  `phone.number` : erreur d'usage `texte manquant : passe-le en argument ou via un pipe ;
  pour t'envoyer un SMS avec bsms send "texte" : bsms config set phone.number <numéro>` (code 2).
  Un alias connu garde le message actuel.
- **Rationale**: la consigne n'est utile que quand la forme courte était visée.

## R6 — Suggestion de `setup` (FR-007)

- **Decision**: `writeSetupNext` écrit `bsms send "Test appairage bsms"` quand `phone.number`
  est réglé (nouveau champ `numberSet` du rapport, hors JSON) ; sinon l'exemple actuel.
- **Rationale**: la forme courte ne marche que si le réglage existe ; le numéro donné par le
  téléphone mais non enregistré garde la forme longue.
