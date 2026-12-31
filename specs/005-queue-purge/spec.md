# Feature Specification: Vider la file et effacer un SMS

**Feature Branch**: `005-queue-purge`

**Created**: 2026-12-31

**Status**: Draft

**Input**: User description: "une commande pour purger totalement la file, et même question pour un SMS donné via son id unique"

## Clarifications

### Session 2026-12-31

- Q: Vider la file supprime-t-il les SMS en attente ou les passe-t-il à l'état « annulé » ? → A: Suppression immédiate et définitive, sans trace dans l'historique ni la DLQ.
- Q: Effacer un SMS par son numéro demande-t-il confirmation ? → A: Seulement si au moins un SMS visé est en attente ; `--force` requis hors terminal ou avec `--json`.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Vider la file d'un coup (Priority: P1)

L'utilisateur a mis en file des SMS qu'il ne veut plus envoyer (tests, message devenu faux,
envoi à un groupe par erreur). Il lance une seule commande, voit combien de SMS vont être
retirés, confirme, et plus aucun d'eux ne partira, même si `queue poll --watch` tourne.

**Why this priority**: c'est la demande principale ; aujourd'hui il faut annuler les SMS un par un.

**Independent Test**: mettre 3 SMS en file sur une base jetable, vider la file avec confirmation,
vérifier que `queue list` est vide et qu'une passe n'envoie rien.

**Acceptance Scenarios**:

1. **Given** 3 SMS en attente, **When** l'utilisateur vide la file dans un terminal et confirme,
   **Then** les 3 SMS sont retirés, la commande l'indique (« 3 SMS retirés de la file
   default ») et `queue list` est vide.
2. **Given** 3 SMS en attente, **When** l'utilisateur refuse la confirmation, **Then** rien ne
   change et la commande l'indique.
3. **Given** des SMS en attente, **When** la commande est lancée hors terminal sans `--force`,
   **Then** elle refuse (erreur d'usage) en indiquant d'ajouter `--force`, et rien ne change.
4. **Given** une file vide, **When** l'utilisateur la vide, **Then** la commande indique
   « file default déjà vide » sans demander de confirmation et réussit.
5. **Given** un SMS en cours d'envoi par une passe, **When** l'utilisateur vide la file,
   **Then** ce SMS n'est pas touché (il est déjà parti vers le téléphone), les autres sont
   retirés et la commande signale le SMS en cours.

---

### User Story 2 - Effacer un SMS donné (Priority: P1)

L'utilisateur veut faire disparaître un SMS précis par son numéro `#n`, qu'il soit en attente
(il ne doit pas partir) ou terminé (il ne veut plus le voir dans l'historique ou la DLQ), sans
attendre la purge automatique.

**Why this priority**: seconde moitié de la demande ; aujourd'hui `queue cancel` n'agit que sur
un SMS en attente et la ligne reste 30 jours.

**Independent Test**: sur une base jetable, effacer un SMS en attente puis un SMS de la DLQ ;
vérifier qu'ils n'apparaissent plus dans `queue list`, `queue history` ni `queue dlq`.

**Acceptance Scenarios**:

1. **Given** le SMS #12 en attente, **When** l'utilisateur l'efface dans un terminal et
   confirme, **Then** il ne partira jamais et n'apparaît plus nulle part ; s'il refuse, rien ne
   change ; hors terminal sans `--force`, erreur d'usage et rien ne change.
2. **Given** le SMS #11 rejeté (DLQ), **When** l'utilisateur l'efface, **Then** il disparaît de
   la DLQ et de l'historique, sans confirmation.
3. **Given** plusieurs numéros (`#3 #4 #7`), **When** l'utilisateur les efface en une
   commande, **Then** chacun est traité et la commande indique ce qui a été effacé et ce qui
   a échoué.
4. **Given** un numéro inexistant, **When** l'utilisateur l'efface, **Then** la commande
   indique que le SMS est introuvable (même message et même code que `queue cancel`).
5. **Given** un SMS en cours d'envoi, **When** l'utilisateur l'efface, **Then** la commande
   refuse et explique qu'il faut attendre la fin de l'envoi.
6. **Given** le SMS #20 rejoué à partir du #11, **When** l'utilisateur efface le #11,
   **Then** le #20 reste intact.

---

### User Story 3 - Repartir d'un historique propre (Priority: P2)

Après des essais, l'utilisateur veut aussi effacer tout l'historique et la DLQ, pas seulement
les SMS en attente, sans toucher à ses contacts, groupes ni réglages.

**Why this priority**: utile mais moins fréquent ; la purge automatique (30 jours) existe déjà.

**Independent Test**: base jetable avec SMS envoyés, rejetés, en attente et des contacts ;
vider tout ; `queue list`, `queue history` et `queue dlq` sont vides, les contacts restent.

**Acceptance Scenarios**:

1. **Given** des SMS en attente, envoyés et en DLQ, **When** l'utilisateur vide la file en
   incluant l'historique et confirme, **Then** tous les SMS de la file (sauf un SMS en cours
   d'envoi) sont effacés, et contacts, groupes et réglages restent intacts.
2. **Given** la même base, **When** l'utilisateur vide la file sans inclure l'historique,
   **Then** seuls les SMS en attente sont retirés ; historique et DLQ restent.

---

### Edge Cases

- Un `queue poll --watch` tourne pendant le vidage : aucun SMS retiré ne doit partir ensuite ;
  le SMS en cours d'envoi termine normalement et garde son résultat.
- Un SMS est ajouté à la file pendant la confirmation : il n'est pas retiré (seuls les SMS
  annoncés dans la confirmation le sont) ; la commande l'indique s'il reste des SMS.
- `--json` : pas de confirmation interactive ; `--force` requis comme hors terminal ; résultat
  en JSON (nombre retiré par état, numéros `#n`), erreurs en JSON comme les autres commandes.
- Numéro donné sous la forme `12` ou `#12`, comme `queue cancel`.
- Un même numéro donné deux fois : traité une seule fois.
- `queue delete` avec des SMS en attente et terminés mélangés : une seule confirmation ; en cas
  de refus, aucun des SMS de la commande n'est effacé.
- Base absente ou illisible : même erreur que les autres commandes `queue`.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: Une commande MUST retirer de la file tous les SMS en attente en une fois : ils sont
  supprimés définitivement (aucune trace dans l'historique ni la DLQ) et ne sont jamais envoyés.
- **FR-002**: Avant de vider, la commande MUST annoncer le nombre de SMS concernés (par priorité
  et, si l'historique est inclus, par état) et demander confirmation dans un terminal.
- **FR-003**: Hors terminal ou avec `--json`, vider la file MUST exiger `--force` ; sinon erreur
  d'usage (code 2) indiquant d'ajouter `--force`, sans rien modifier.
- **FR-004**: Un SMS en cours d'envoi MUST NOT être retiré ni effacé ; la commande le signale.
- **FR-005**: Une commande MUST effacer définitivement un ou plusieurs SMS désignés par leur
  numéro, qu'ils soient en attente ou terminés (envoyé, rejeté, résultat inconnu, expiré,
  annulé) ; ils disparaissent de la liste, de l'historique et de la DLQ.
- **FR-006**: Effacer des SMS par leur numéro MUST demander confirmation dans un terminal quand au
  moins un d'eux est en attente (la confirmation liste les `#n` en attente) ; hors terminal ou
  avec `--json`, `--force` est alors requis (sinon erreur d'usage, code 2, rien n'est modifié).
  Effacer uniquement des SMS terminés MUST NOT demander de confirmation.
- **FR-007**: Un numéro introuvable MUST produire le même message et le même code de sortie que
  `queue cancel` ; avec plusieurs numéros, les autres sont quand même traités et le code de
  sortie signale l'échec.
- **FR-008**: L'utilisateur MUST pouvoir choisir d'effacer aussi l'historique et la DLQ lors du
  vidage ; par défaut, seuls les SMS en attente sont retirés.
- **FR-009**: Vider ou effacer MUST NOT toucher aux contacts, groupes, réglages, ni aux SMS
  d'autres files.
- **FR-010**: Effacer un SMS MUST NOT effacer ni modifier les SMS rejoués à partir de lui.
- **FR-011**: Les messages et la sortie JSON MUST indiquer les numéros `#n` et les nombres, sans
  numéro de téléphone, alias ni texte de SMS.
- **FR-012**: Le vidage MUST être atomique vis-à-vis d'une passe en cours : un SMS est soit
  retiré, soit envoyé, jamais les deux, jamais perdu entre les deux.
- **FR-013**: Le README et l'aide MUST décrire les deux commandes, la confirmation, `--force` et
  la différence avec `queue cancel` et la purge automatique.

### Key Entities

- **SMS en file** : numéro `#n`, état, priorité, file ; un SMS retiré ou effacé n'existe plus
  pour aucune commande `queue`.
- **Bilan de vidage** : nombre de SMS retirés par état, SMS en cours laissés en place, nombre
  restant.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Vider une file de 100 SMS prend une seule commande et une confirmation, en moins
  d'une seconde.
- **SC-002**: Après vidage confirmé, 0 SMS retiré n'est envoyé, y compris avec une passe
  continue en cours.
- **SC-003**: Après effacement, le SMS n'apparaît dans aucune des commandes de consultation de
  la file.
- **SC-004**: Hors terminal sans `--force`, vider la file ou effacer un SMS en attente ne modifie
  aucun SMS (code 2).
- **SC-005**: Contacts, groupes et réglages sont identiques avant et après un vidage complet.

## Assumptions

- « Retirer » un SMS en attente le supprime de la base (clarification du 2026-12-31) ;
  `queue cancel` reste disponible pour garder une trace (état « annulé »).
- Le vidage s'applique à la file courante (`default`), la seule aujourd'hui.
- Noms de commande pressentis : `bsms queue purge` (vidage, `--all` pour inclure l'historique,
  `--force`) et `bsms queue delete <id>...` (effacement) ; à confirmer au plan.
- La confirmation reprend le mécanisme existant de l'envoi à un groupe (terminal requis,
  `--force` sinon).
- La purge automatique par ancienneté (`BSMS_RETENTION`) est inchangée.
