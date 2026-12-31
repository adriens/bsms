# Feature Specification: Envoi immédiat après mise en file

**Feature Branch**: `006-send-autopoll`

**Created**: 2026-12-31

**Status**: Draft

**Input**: User description: "par défaut, c'est mieux de poller directement : le processus de file est fait pour être résilient aux coupures Bluetooth ou autres. `send --queue` enchaîne une passe immédiate ; `--no-poll` garde la mise en file seule."

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Mettre en file et envoyer dans la foulée (Priority: P1)

L'utilisateur envoie un SMS avec `bsms send --queue`. Le SMS est enregistré dans la file
(rien n'est perdu), puis une passe de traitement démarre aussitôt dans la même commande :
si le téléphone est joignable, le SMS part tout de suite ; sinon il reste en file et partira
à la prochaine passe (manuelle ou service), sans que l'utilisateur ait à y penser.

**Why this priority**: c'est la demande ; aujourd'hui `send --queue` n'envoie rien, et l'on
oublie de lancer `queue poll` (3 SMS restés en attente chez l'utilisateur).

**Independent Test**: base jetable, téléphone simulé joignable : `send --queue` → le SMS est
« envoyé » dans `queue history` sans autre commande ; téléphone injoignable : le SMS reste
« en attente » dans `queue list`.

**Acceptance Scenarios**:

1. **Given** un téléphone joignable, **When** l'utilisateur lance `bsms send --queue <dest> "texte"`,
   **Then** la commande indique la mise en file (`#n`), puis le traitement, puis le résultat
   (accepté par le téléphone), et le SMS est dans l'historique à l'état « envoyé ».
2. **Given** un téléphone injoignable, **When** l'utilisateur lance la même commande, **Then** le
   SMS reste en file, la commande l'indique clairement (« reste en file, nouvel essai à la
   prochaine passe ») et le SMS n'est ni perdu ni marqué en échec.
3. **Given** un terminal, **When** la passe s'exécute, **Then** l'affichage animé de `queue poll`
   (étape, `#n`, progression) est utilisé ; hors terminal, avec `--json`, `--plain` ou
   `TERM=dumb`, la sortie est brute.
4. **Given** un envoi à un groupe avec `--queue`, **When** la commande s'exécute, **Then** tous les
   SMS du groupe sont mis en file puis traités dans la même passe.

---

### User Story 2 - Seulement mettre en file (Priority: P1)

L'utilisateur (script, cron, préparation hors ligne) veut l'ancien comportement : enregistrer
le SMS sans tenter de contacter le téléphone.

**Why this priority**: compatibilité des scripts existants et usage hors portée.

**Independent Test**: `send --queue --no-poll` sur base jetable : aucun appel au téléphone, le
SMS est « en attente », sortie identique à la v0.5.0.

**Acceptance Scenarios**:

1. **Given** `--no-poll`, **When** l'utilisateur met un SMS en file, **Then** aucune connexion
   Bluetooth n'est tentée et la sortie (texte et JSON) est identique à celle de la v0.5.0.
2. **Given** `--no-poll` sans `--queue`, **When** la commande est lancée, **Then** erreur d'usage
   (code 2) : l'option n'a de sens qu'avec `--queue`.

---

### User Story 3 - Cohabiter avec le service en continu (Priority: P2)

Le service `bsms queue poll --watch` tourne déjà. L'utilisateur met un SMS en file : il ne doit
partir qu'une fois, et la commande ne doit pas rester bloquée.

**Why this priority**: configuration recommandée par le README ; un doublon dérange une vraie
personne (principe III).

**Independent Test**: verrou de transfert tenu par un autre processus : `send --queue` rend la main
après le délai `--timeout`, le SMS reste en file, aucun envoi en double.

**Acceptance Scenarios**:

1. **Given** une passe en cours dans un autre processus, **When** l'utilisateur lance `send --queue`,
   **Then** la commande attend le verrou au plus `--timeout` ; si elle ne l'obtient pas, elle
   indique que le SMS reste en file et sera envoyé par la passe en cours ou la suivante.
2. **Given** le SMS déjà envoyé par le service avant que la passe de la commande démarre, **When** la
   passe démarre, **Then** elle ne le renvoie pas.

---

### Edge Cases

- `--dry-run` avec `--queue` reste interdit (inchangé).
- Ctrl+C pendant la passe : le SMS reste en file (ou dans l'état atteint), terminal rétabli,
  comme `queue poll`.
- Le SMS mis en file est expiré avant la passe (TTL très court) : il passe « expiré », signalé.
- Le texte nécessitant plusieurs SMS : avertissement inchangé.
- `--verbose` : étapes de connexion affichées comme pour `queue poll`.
- Aucun téléphone compatible appairé ou plusieurs sans `--device` : le SMS reste en file, message
  explicite indiquant quoi faire (`--device`).
- Rappel « urgent » actuel (« lance bsms queue poll ») : affiché seulement avec `--no-poll` ou si
  le SMS reste en file.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: Par défaut, `send --queue` MUST enregistrer le ou les SMS dans la file, puis lancer
  dans la même commande une passe de traitement identique à `bsms queue poll`.
- **FR-002**: L'enregistrement MUST être terminé et durable avant toute tentative Bluetooth : un
  échec ou une interruption de la passe ne perd jamais le SMS.
- **FR-003**: La passe MUST traiter toute la file, exactement comme `queue poll` (par priorité
  puis ancienneté) : des SMS plus anciens déjà en attente partent aussi, et le nouveau SMS
  passe après les plus prioritaires.
- **FR-004**: `--no-poll` MUST rétablir exactement le comportement de la v0.5.0 (mise en file
  seule, aucune connexion, même sortie) ; `--no-poll` sans `--queue` est une erreur d'usage.
- **FR-005**: Si le téléphone est injoignable ou le verrou de transfert occupé au-delà de
  `--timeout`, le SMS MUST rester en file et la commande MUST l'indiquer, avec quoi faire
  (attendre le service, lancer `bsms queue poll`).
- **FR-006**: Le code de sortie MUST être celui du bilan de la passe, comme `queue poll` : 0 file
  traitée, 4 SMS encore en attente (téléphone injoignable, verrou occupé), 1 SMS rejeté ou
  erreur, 3 résultat inconnu. Un échec de la mise en file elle-même garde ses codes actuels.
- **FR-007**: Un SMS MUST NOT être envoyé deux fois, même si une autre passe tourne en même temps.
- **FR-008**: La sortie MUST suivre les règles de `queue poll` : affichage animé dans un terminal,
  journal brut sinon ; `--plain` disponible ; aucune ligne de traitement ne contient de numéro,
  d'alias ni de texte (la ligne de mise en file garde le destinataire, comme aujourd'hui).
- **FR-009**: Avec `--json`, la sortie MUST être un seul document contenant la mise en file
  (comme aujourd'hui) et le bilan de la passe (comme `queue poll --json`).
- **FR-010**: Le README et l'aide de `send` et de `queue` MUST décrire le nouveau comportement par
  défaut, `--no-poll`, et retirer l'affirmation « rien ne part tout seul ».

### Key Entities

- **SMS en file** : inchangé ; la commande en crée un ou plusieurs (`#n`) puis la passe les fait
  évoluer (envoyé, rejeté, résultat inconnu, expiré, ou reste en attente).
- **Bilan de passe** : celui de `queue poll` (envoyés, rejetés, inconnus, expirés, en attente).

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Avec un téléphone joignable, un SMS mis en file est accepté par le téléphone en une
  seule commande, sans `queue poll` manuel.
- **SC-002**: Avec un téléphone injoignable, 100 % des SMS mis en file restent en attente et sont
  envoyés par la passe suivante, sans nouvelle saisie.
- **SC-003**: Avec `--no-poll`, la sortie texte et JSON est identique octet pour octet à la v0.5.0.
- **SC-004**: Avec une passe concurrente, 0 SMS envoyé en double, et la commande rend la main en au
  plus `--timeout` + 1 s d'attente du verrou.
- **SC-005**: Aucune sortie de traitement ne contient de numéro, d'alias ni de texte de SMS.

## Clarifications

### Session 2026-12-31

- Q: La passe envoie toute la file ou seulement les nouveaux SMS ? → A: toute la file, par priorité, comme `queue poll`.
- Q: Quel code de sortie après la passe ? → A: le code du bilan de la passe (0/4/1/3), comme `queue poll`.

## Assumptions

- Changement de comportement par défaut assumé (décision de l'utilisateur, 2026-12-31) : il
  apparaîtra dans les notes de version ; les scripts qui veulent l'ancien comportement ajoutent
  `--no-poll`. Un script qui attendait 0 après `--queue` peut recevoir 4 (SMS resté en file).
- `--timeout` garde son sens de `queue poll` (chaque étape), et s'applique aussi à l'attente du
  verrou de transfert.
- Pas de réglage persistant (`config set`) pour désactiver la passe : `--no-poll` suffit pour
  l'instant.
- `send` sans `--queue` (envoi immédiat) est inchangé.
- La future commande d'envoi en masse par CSV s'appuiera sur ce comportement.
