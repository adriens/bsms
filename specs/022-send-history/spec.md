# Feature Specification: Tout envoi passe par la file

**Feature Branch**: `022-send-history`

**Created**: 2027-01-01

**Status**: Draft

**Input**: User description: "Dans le tableau de bord je ne vois pas défiler les SMS soumis puis envoyés (`uptime | bsms send +687XXXXXX`) : je veux les voir en base. Il faut que cela passe par la queue et que ce soit pollé dans la foulée pour être envoyé."

## Clarifications

### Session 2027-01-01

- Q: Priorité par défaut d'un `bsms send` sans `--priority` ? → A: `low`, comme `--queue`.
- Q: Format de sortie de `bsms send` ? → A: celui de `send --queue` (mise en file, puis la passe) ; l'ancien format direct disparaît, les codes de sortie restent ceux de la passe.
- Q: `uptime | bsms send` sans destinataire ? → A: envoi à `phone.number` s'il est réglé, comme la forme courte de la 021 ; sinon une erreur d'usage en français.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - `bsms send` met en file puis envoie aussitôt (Priority: P1)

L'utilisateur tape `uptime | bsms send +687000001` (ou `bsms send rastadidi "Bonjour"`, `bsms send famille …`, `bsms send "texte"`) sans `--queue`. Le SMS est d'abord enregistré dans la file, puis une passe part aussitôt, exactement comme `bsms send --queue` aujourd'hui. Le tableau de bord montre « soumis » puis « envoyé », et les compteurs en tiennent compte.

**Why this priority**: c'est la demande. Aujourd'hui, un envoi direct ne laisse aucune trace et se perd si le téléphone est injoignable. La constitution (VI) veut que tout SMS soumis soit mis en file, puis envoyé dès que possible.

**Independent Test**: tableau de bord ouvert, faux téléphone ; `bsms send +687000001 "texte"` fait apparaître en moins de 5 s « soumis » puis « envoyé », et la carte « Envoyés » augmente.

**Acceptance Scenarios**:

1. **Given** un téléphone joignable, **When** `bsms send <destinataire> "texte"` sans `--queue`, **Then** le SMS est mis en file, puis envoyé par une passe lancée aussitôt ; le code de sortie est celui de la passe (0 envoyé).
2. **Given** un téléphone injoignable, **When** `bsms send …`, **Then** le SMS reste en file ; le message indique qu'il partira à la prochaine passe (ou avec `serve`), code 4 ; rien n'est perdu.
3. **Given** `bsms serve` lancé sur cette base, **When** `bsms send …`, **Then** la commande laisse `serve` envoyer et suit le résultat jusqu'à `--timeout`, comme `send --queue` aujourd'hui.
4. **Given** un rejet ou un résultat inconnu, **When** la passe se termine, **Then** le SMS va en DLQ (code 1 ou 3) et n'est jamais renvoyé automatiquement.
5. **Given** un groupe, **When** `bsms send famille "texte"` (confirmé ou `--force`), **Then** un SMS par membre est mis en file, puis la passe les envoie.
6. **Given** `--dry-run`, **When** l'essai à blanc, **Then** rien n'est mis en file (inchangé).
7. **Given** `--no-poll`, `--priority` ou `--ttl` sans `--queue`, **When** `bsms send …`, **Then** ils s'appliquent (ils ne sont plus refusés) ; `--no-poll` met seulement en file.

---

### User Story 2 - `--queue` reste accepté (Priority: P2)

Les scripts existants qui passent `--queue` continuent de fonctionner à l'identique.

**Why this priority**: stabilité de la CLI (constitution V) ; secondaire car c'est un maintien.

**Independent Test**: `bsms send --queue --no-poll +687000001 "x"` donne la même sortie et le même code qu'avant.

**Acceptance Scenarios**:

1. **Given** `bsms send --queue …`, **When** la commande s'exécute, **Then** le comportement, la sortie et le code sont identiques à `bsms send …` sans `--queue`.
2. **Given** `--queue` et `--dry-run`, **When** la commande s'exécute, **Then** l'erreur d'usage actuelle est conservée.

---

### User Story 3 - `uptime | bsms send` t'envoie le résultat (Priority: P2)

Sans destinataire, avec le texte sur l'entrée standard (pipe ou fichier), et `phone.number` réglé, `bsms send` envoie à soi-même, comme `bsms send "texte"` (021). L'envoi passe aussi par la file.

**Why this priority**: homogénéité avec la forme courte, et usage naturel pour les scripts (`uptime | bsms send`, `df -h | bsms send`).

**Independent Test**: `phone.number` réglé ; `echo ok | bsms send` met en file un SMS vers ce numéro et l'envoie, avec la ligne `→ à toi-même (<numéro>)`.

**Acceptance Scenarios**:

1. **Given** `phone.number` réglé, **When** `uptime | bsms send`, **Then** la ligne `→ à toi-même (<numéro>)` s'affiche sur la sortie d'erreur (hors `--json`, masquée avec `--mask`), puis le SMS est mis en file vers ce numéro et envoyé.
2. **Given** `phone.number` non réglé, **When** `uptime | bsms send`, **Then** une erreur d'usage en français (code 2) indique `bsms config set phone.number <numéro>` ou de donner un destinataire ; rien n'est mis en file.
3. **Given** un terminal (pas de pipe), **When** `bsms send` sans argument, **Then** une erreur d'usage en français (code 2) donne la forme attendue (`bsms send <destinataire> "texte"` ou `bsms send "texte"`), au lieu du message anglais de la bibliothèque.
4. **Given** `phone.number` réglé, **When** `uptime | bsms send --dry-run`, **Then** l'essai à blanc vise ce numéro, sans rien mettre en file.

### Edge Cases

- Pas encore de base : le premier `bsms send` la crée (dossier `0700`, base `0600`), comme `send --queue`.
- Base de démo (`BSMS_DB`) : le garde-fou actuel s'applique. La mise en file est permise, la passe refuse d'envoyer.
- Destinataire invalide, introuvable ou refusant les SMS, texte trop long, groupe non confirmé : refusé avant la mise en file, rien n'est enregistré (inchangé).
- La file contient déjà des SMS en attente : la passe les traite aussi, par priorité, comme `send --queue` ; sans `--priority`, la priorité est `low`, comme `--queue`.
- Interruption (Ctrl-C) pendant la passe : le SMS reste en file, code 4.
- Pipe ou texte sur l'entrée standard (`uptime | bsms send …`) : le texte est lu puis mis en file. Sans destinataire : envoi à soi-même (US3).
- Entrée standard vide (`true | bsms send`) : refusée comme tout texte vide.
- Envoi à soi-même (`bsms send "texte"`, 021) : même règle, avec la ligne `→ à toi-même`.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: `bsms send` (hors `--dry-run`) MUST mettre chaque SMS en file avant tout contact avec le téléphone, quelle que soit la présence de `--queue`.
- **FR-002**: Sauf `--no-poll`, la mise en file MUST être suivie aussitôt d'une passe, ou du suivi de `serve` quand il traite cette base, comme `send --queue` aujourd'hui.
- **FR-003**: Le code de sortie MUST être celui de la passe : 0 envoyé, 4 encore en attente, 1 rejeté, 3 inconnu.
- **FR-004**: Un SMS qui ne part pas tout de suite MUST rester en file pour une passe suivante. Un SMS au résultat inconnu MUST NOT être renvoyé automatiquement (III).
- **FR-005**: `--priority`, `--ttl` et `--no-poll` MUST être acceptés sans `--queue`. `--queue` MUST rester accepté, sans effet supplémentaire.
- **FR-006**: Le tableau de bord, la console, l'API, `bsms queue` et les mesures MUST montrer ces SMS comme tout SMS de la file, avec l'origine CLI, sans numéro, nom, alias ni texte dans le journal d'événements (II).
- **FR-007**: La sortie humaine et `--json` de `bsms send` MUST être celles de `send --queue` : « en file #id … », puis l'affichage de la passe ; JSON `{"queued":true,"sms":…,"poll":…}`. L'ancien format direct (`{"result":"accepted",…}`) disparaît.
- **FR-012**: Sans `--priority`, la priorité MUST être `low`.
- **FR-008**: `--dry-run` et tout refus avant envoi MUST NOT rien mettre en file.
- **FR-010**: Sans argument et avec l'entrée standard redirigée (pipe ou fichier), `bsms send` MUST viser `phone.number` et afficher la ligne `→ à toi-même` comme la forme courte de la 021. Sans `phone.number`, il MUST refuser avec une erreur d'usage (code 2) qui indique comment le régler.
- **FR-011**: `bsms send` sans argument au terminal MUST donner une erreur d'usage en français (code 2) avec les formes acceptées.
- **FR-009**: L'aide de `send` et le README MUST décrire le nouveau comportement. Les textes qui opposent envoi direct et `--queue` MUST être mis à jour.

### Key Entities

- **SMS de la file** (existant) : destinataire, texte, priorité, échéance, état, groupe ; désormais créé par tout `bsms send`.
- **Événement** (existant) : soumis, envoyé, rejeté, inconnu ; origine CLI.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: 100 % des SMS soumis par `bsms send` apparaissent dans l'historique et le tableau de bord, qu'ils partent ou non.
- **SC-002**: Avec le téléphone joignable et une file vide, un `bsms send` est accepté par le téléphone dans le même délai qu'avant, à 1 s près.
- **SC-003**: 0 SMS perdu quand le téléphone est injoignable : il part à la passe suivante.
- **SC-004**: 0 renvoi automatique d'un SMS au résultat inconnu.
- **SC-005**: Les scripts qui utilisent `bsms send --queue` fonctionnent sans changement ; ceux qui lisent les codes de sortie de `bsms send` aussi (0, 1, 3, plus 4 désormais possible).

## Assumptions

- L'échéance par défaut reste celle de la file (24 h).
- Le numéro et le texte sont stockés dans la base locale, comme aujourd'hui avec `--queue`. Ils restent hors du journal d'événements et du tableau de bord (II).
- Les envois directs faits avant cette version ne sont pas repris.
- Un seul transfert Bluetooth à la fois : l'attente de son tour reste bornée par `--timeout`.
- Cette évolution applique le principe VI de la constitution à `bsms send` sans `--queue`.
