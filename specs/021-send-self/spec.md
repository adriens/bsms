# Feature Specification: Envoi à soi-même (`bsms send "texte"`)

**Feature Branch**: `021-send-self`

**Created**: 2027-01-01

**Status**: Draft

**Input**: User description: "#72 point 3 : `bsms send "texte"` envoie au numéro `phone.number`, sans ressaisir son numéro ; la suggestion de fin de `setup` devient `bsms send "Test appairage bsms"`."

## Clarifications

### Session 2027-01-01

- Q: Quelle protection contre un alias mal tapé (`bsms send rastadid`), qui partirait vers soi ? → A: aucune confirmation ; une ligne d'information sur la sortie d'erreur indique l'envoi à soi-même et le numéro, avant l'envoi. Une faute de frappe coûte au pire un SMS à soi-même, visible aussitôt.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - S'envoyer un SMS sans ressaisir son numéro (Priority: P1)

Son numéro réglé (`phone.number`, enregistré par `bsms setup`), l'utilisateur tape `bsms send "Réunion à 14 h"` : le SMS part vers son propre téléphone, comme s'il avait tapé son numéro.

**Why this priority**: c'est la demande : un premier essai, un pense-bête ou une alerte à soi-même sans copier-coller son numéro.

**Independent Test**: régler `phone.number`, lancer `bsms send "texte"` au terminal : le téléphone envoie le SMS au numéro réglé, une ligne l'annonce.

**Acceptance Scenarios**:

1. **Given** `phone.number` réglé et un terminal, **When** `bsms send "Réunion à 14 h"`, **Then** la ligne `→ à toi-même (<numéro>)` s'affiche sur la sortie d'erreur, puis le SMS part vers `phone.number` avec les mêmes résultats, codes et sorties qu'un envoi à ce numéro.
2. **Given** `phone.number` réglé, **When** l'unique argument est un numéro ou l'alias d'un contact ou d'un groupe, **Then** rien ne change : il reste le destinataire (texte en argument manquant → erreur actuelle au terminal, lecture de l'entrée standard sinon).
3. **Given** `phone.number` réglé, **When** l'entrée standard vient d'un pipe ou d'un fichier (`uptime | bsms send rastadidi`), ou le texte est `-`, **Then** rien ne change : l'unique argument est le destinataire.
4. **Given** `phone.number` non réglé, **When** `bsms send "texte"` au terminal, **Then** l'erreur d'usage actuelle (texte manquant, code 2) indique en plus comment régler `phone.number` pour s'envoyer un SMS ainsi ; rien n'est envoyé.
5. **Given** `phone.number` réglé, **When** `bsms send --queue "texte"` ou `bsms send --dry-run "texte"`, **Then** la même règle s'applique : mise en file, ou essai à blanc, vers `phone.number`.
6. **Given** `--json`, **When** l'envoi à soi-même, **Then** le document JSON est celui d'un envoi à ce numéro ; la ligne `→ à toi-même` n'apparaît pas.

---

### User Story 2 - La fin de `setup` suggère la forme courte (Priority: P2)

Quand `phone.number` est réglé, la suggestion de fin de `bsms setup` devient `bsms send "Test appairage bsms"` au lieu de `bsms send <numéro> "Test appairage bsms"`.

**Why this priority**: elle fait découvrir la forme courte là où l'utilisateur en a besoin ; secondaire car l'envoi marche sans.

**Independent Test**: `bsms setup` complet avec `phone.number` réglé et le SMS de test refusé : la ligne « Essaie : » propose `bsms send "Test appairage bsms"`.

**Acceptance Scenarios**:

1. **Given** `phone.number` réglé et le SMS de test non accepté (refusé, absent, hors terminal), **When** la fin de `setup`, **Then** la suggestion est `bsms send "Test appairage bsms"`.
2. **Given** `phone.number` non réglé, **When** la fin de `setup`, **Then** la suggestion reste celle d'aujourd'hui (numéro donné par le téléphone, sinon exemple fictif).
3. **Given** le SMS de test accepté, **When** la fin de `setup`, **Then** aucune suggestion `bsms send` (inchangé).

### Edge Cases

- Alias mal tapé (`bsms send rastadid`), `phone.number` réglé, au terminal : le SMS « rastadid » part vers soi-même, annoncé par la ligne `→ à toi-même` (choix assumé, Clarifications).
- L'argument unique ressemble à un numéro (commence par `+`, un chiffre ou `(`) : c'est toujours un destinataire, jamais un texte, même invalide.
- Texte vide ou blanc (`bsms send ""`) : refusé comme aujourd'hui pour un texte vide.
- Texte commençant par `-` : `bsms send -- "-1 °C"` envoie à soi-même.
- Pas de base (jamais créée) : `phone.number` n'est pas réglé → cas du scénario 4 de US1 ; la commande n'en crée pas une.
- `--mask` : le numéro de la ligne `→ à toi-même` est masqué.
- `phone.number` réglé au format local (sans indicatif) : il est utilisé tel quel, comme si l'utilisateur l'avait tapé.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: `bsms send` avec un seul argument, l'entrée standard au terminal, un argument qui n'est ni semblable à un numéro ni l'alias d'un contact ou d'un groupe, et `phone.number` réglé, MUST traiter l'argument comme le texte et `phone.number` comme le destinataire.
- **FR-002**: Dans tout autre cas, le comportement de `bsms send` MUST rester inchangé (destinataire, lecture de l'entrée standard, erreurs, codes).
- **FR-003**: Avant l'envoi, hors `--json`, bsms MUST écrire sur la sortie d'erreur `→ à toi-même (<numéro>)`, le numéro mis en forme et masqué avec `--mask` ; aucune confirmation n'est demandée.
- **FR-004**: L'envoi à soi-même MUST avoir les mêmes effets, résultats, codes de sortie, sorties et historique qu'un envoi au numéro `phone.number` tapé en destinataire, y compris avec `--queue`, `--no-poll`, `--priority`, `--ttl` et `--dry-run`.
- **FR-005**: Quand `phone.number` n'est pas réglé, l'erreur « texte manquant » au terminal MUST indiquer la commande pour régler `phone.number` ; le code de sortie reste 2.
- **FR-006**: La vérification d'alias MUST ne jamais créer la base de données.
- **FR-007**: La fin de `bsms setup` MUST suggérer `bsms send "Test appairage bsms"` quand `phone.number` est réglé et que le SMS de test n'a pas été accepté ; sinon la suggestion est inchangée.
- **FR-008**: L'aide de `bsms send` (description et exemples) et le README MUST documenter la forme courte, sa règle et la ligne `→ à toi-même`.

### Key Entities

- **Réglage `phone.number`**: numéro du téléphone de l'utilisateur, déjà existant ; destinataire implicite de la forme courte.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Avec `phone.number` réglé, s'envoyer un SMS ne demande que le texte : une commande, aucun numéro à taper ni à copier.
- **SC-002**: 100 % des formes d'appel existantes de `bsms send` (numéro, alias, groupe, pipe, `-`, options) gardent leur comportement, vérifié par la suite de tests existante.
- **SC-003**: Chaque envoi à soi-même est annoncé avant l'envoi par une ligne lisible (hors `--json`) : aucun envoi implicite silencieux.
- **SC-004**: Sans `phone.number`, l'utilisateur apprend en une erreur comment activer la forme courte.

## Assumptions

- La forme courte est propre à la ligne de commande ; l'API et le tableau de bord ne changent pas.
- Le numéro de la ligne `→ à toi-même` s'affiche comme les autres numéros de bsms : mis en forme, masqué seulement avec `--mask`.
- Aucune confirmation : un SMS à soi-même n'a pas de conséquence pour un tiers (Clarifications).
- `phone.number` est celui enregistré par `bsms setup` (feature 020) ou `bsms config set`.
