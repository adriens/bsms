# Feature Specification: Setup guidé jusqu'au bout

**Feature Branch**: `020-setup-guide`

**Created**: 2027-01-01

**Status**: Draft

**Input**: User description: "Je veux que l'on guide le user jusqu'au bout dans le processus de setup, y compris pour la saisie de son numéro : prends cela en charge." Périmètre retenu : numéro du téléphone + SMS de test de fin d'installation (issue #68) + animations de setup (issue #72, première partie).

## Contexte

À la fin de `bsms setup`, l'installation est déclarée terminée et deux commandes sont suggérées,
dont `bsms send <numéro> "Test appairage bsms"` à copier-coller. Deux manques :

- **Le numéro du téléphone n'est pas enregistré** quand le téléphone le fournit : il sert
  seulement à l'exemple final. `phone.number` reste vide, `bsms about` n'affiche que l'indicatif,
  et la question n'est pas posée puisque le numéro est « connu ». Seul un numéro tapé par
  l'utilisateur, quand le téléphone ne le donne pas, est enregistré.
- **L'envoi et la réception ne sont jamais vérifiés** de bout en bout : l'utilisateur doit
  lancer l'essai lui-même et vérifier la réception à la main (#68).
- **Setup paraît figé** pendant les étapes longues (lecture du réseau, vérifications) : aucune
  animation ne montre qu'il travaille (#72).

## Clarifications

### Session 2027-01-01

- Q: Périmètre ? → A: numéro du téléphone (US1), SMS de test (#68, US2) et animations de setup
  (#72 première partie, US3) ; `bsms send "texte"` vers soi-même reste dans #72.
- Q: Réponse par défaut du SMS de test ? → A: oui, `[O/n]` ; la question affiche le numéro
  (constitution III) et la touche vaut acceptation explicite (constitution IV).
- Q: Historique du SMS de test ? → A: envoi direct comme `bsms send` (aucun historique) ; la
  vérification de réception ne l'enregistre pas, la relève habituelle s'en charge.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Le numéro du téléphone est enregistré (Priority: P1)

Pendant `bsms setup` dans un terminal, quand `phone.number` n'est pas réglé, l'utilisateur est
guidé pour l'enregistrer : le numéro fourni par le téléphone lui est proposé (une touche le
garde), sinon il le tape. Ensuite `bsms about` affiche le numéro et les commandes qui en
dépendent (exemple final, SMS de test) l'utilisent.

**Why this priority**: c'est la demande explicite ; sans numéro enregistré, ni le SMS de test
ni l'affichage du numéro ne fonctionnent.

**Independent Test**: base neuve, téléphone qui fournit son numéro : lancer `bsms setup`,
répondre Entrée à la proposition ; `bsms config get phone.number` donne ce numéro. Même essai
avec un téléphone qui ne le fournit pas : taper un numéro invalide puis valide.

**Acceptance Scenarios**:

1. **Given** `phone.number` vide et le téléphone qui fournit son numéro, **When** setup arrive
   à la fin, **Then** il affiche « Numéro de ce téléphone : <numéro>. Le garder ? [O/n] » ;
   Entrée ou « o » l'enregistre dans `phone.number`.
2. **Given** la même situation, **When** l'utilisateur répond « n », **Then** setup lui demande
   de taper le numéro (même saisie qu'au scénario 3).
3. **Given** `phone.number` vide et le téléphone qui ne fournit pas son numéro, **When** setup
   arrive à la fin, **Then** il demande « Numéro de ce téléphone (Entrée pour passer) : » ; un
   numéro invalide affiche la raison et la question revient ; un numéro valide est enregistré.
4. **Given** un numéro local (sans indicatif) et l'indicatif du pays réglé, **When**
   l'utilisateur le tape, **Then** il est accepté et enregistré au format international.
5. **Given** l'utilisateur qui passe la question (Entrée sans rien taper), **When** le rapport
   s'affiche, **Then** une ligne d'avertissement indique que le numéro n'est pas réglé et donne
   la commande pour le régler ; la question revient au prochain setup.
6. **Given** `phone.number` déjà réglé, **When** setup se déroule, **Then** aucune question sur
   le numéro n'est posée.
7. **Given** `--json` ou une sortie hors terminal, **When** setup se déroule, **Then** aucune
   question n'est posée et rien n'est enregistré.

---

### User Story 2 - Un SMS de test vérifie l'envoi et la réception (Priority: P2)

À la fin d'un setup réussi, dans un terminal et avec `phone.number` réglé, setup propose
d'envoyer un SMS de test au téléphone lui-même, puis attend de le recevoir. L'utilisateur voit
en une minute au plus si l'envoi et la réception fonctionnent, sans rien copier-coller.

**Why this priority**: c'est le vrai « bout » du parcours, mais il dépend du numéro (US1).

**Independent Test**: `phone.number` réglé, setup complet ; répondre Entrée à la proposition ;
les lignes « ✓ SMS de test accepté par le téléphone » puis « ✓ Réception du SMS de test » apparaissent.

**Acceptance Scenarios**:

1. **Given** un setup complet, un terminal et `phone.number` réglé, **When** le rapport est
   affiché, **Then** setup demande « Envoyer un SMS de test à <numéro> ? [O/n] ».
2. **Given** la réponse oui (Entrée ou « o »), **When** l'envoi aboutit, **Then** setup affiche
   « ✓ SMS de test accepté par le téléphone » puis attend la réception avec une indication d'attente.
3. **Given** le SMS de test reçu par le téléphone, **When** setup le retrouve dans les messages
   reçus, **Then** il affiche « ✓ Réception du SMS de test » (avec le délai).
4. **Given** un SMS non retrouvé après le délai d'attente, **When** l'attente se termine,
   **Then** setup affiche un avertissement avec la cause probable et la commande pour vérifier
   plus tard ; l'installation reste déclarée terminée.
5. **Given** un envoi en échec, **When** l'erreur revient, **Then** setup affiche
   l'avertissement avec la cause (comme `bsms send`) et ne tente pas la réception.
6. **Given** la réponse « n », **When** setup se termine, **Then** aucun SMS n'est envoyé et la
   suggestion `bsms send … "Test appairage bsms"` reste affichée.
7. **Given** `--json`, une sortie hors terminal, un setup incomplet ou `phone.number` vide,
   **When** setup se termine, **Then** aucun SMS n'est proposé ni envoyé.

---

### User Story 3 - Setup montre qu'il travaille (Priority: P3)

Pendant les étapes qui attendent le téléphone ou Bluetooth (vérification de l'installation,
connexion, test d'accès aux messages, lecture du réseau, envoi et réception du SMS de test),
setup affiche le même indicateur animé que les autres commandes de bsms, remplacé par le
résultat de l'étape. L'utilisateur ne se demande plus si setup est bloqué.

**Why this priority**: confort ; le parcours fonctionne sans, mais paraît figé (retour de
l'utilisateur, #72).

**Independent Test**: lancer `bsms setup` dans un terminal : chaque étape d'attente montre
l'indicateur animé puis son résultat ; `bsms setup | cat` et `bsms setup --json` n'en
montrent aucun.

**Acceptance Scenarios**:

1. **Given** un terminal, **When** setup lit le réseau du téléphone, **Then** l'indicateur
   animé accompagne « Lecture du réseau du téléphone… » jusqu'au résultat, qui le remplace.
2. **Given** un terminal, **When** setup vérifie l'installation (Bluetooth, service de
   transfert, adaptateur, téléphone, accès aux messages), **Then** l'indicateur animé est
   affiché pendant la vérification, puis la liste des vérifications (✓, !, ✗) le remplace.
3. **Given** un terminal, **When** setup se connecte, teste l'accès aux messages, envoie ou
   attend le SMS de test, **Then** chaque étape a son indicateur animé remplacé par son résultat.
4. **Given** une sortie hors terminal ou `--json`, **When** setup se déroule, **Then** aucun
   caractère d'animation ni de retour en début de ligne n'est écrit.
5. **Given** une question posée à l'utilisateur, **When** elle s'affiche, **Then** aucune
   animation ne tourne en même temps (la question reste lisible).

### Edge Cases

- Le téléphone fournit un numéro différent de `phone.number` déjà réglé : le réglage prime,
  aucune question (l'utilisateur le change avec `bsms config set`).
- Numéro fourni par le téléphone invalide pour bsms : traité comme s'il n'était pas fourni
  (saisie manuelle).
- Ctrl+C pendant une question ou l'attente de réception : abandon propre, comme les autres
  questions de setup ; le SMS déjà envoyé n'est pas annulé.
- `bsms serve` lancé en même temps : l'envoi de test respecte l'accès exclusif au téléphone
  (il attend son tour) et la relève de `serve` peut récupérer le SMS ; setup le retrouve
  quand même.
- Réception désactivée (`inbox.enabled` false) : la vérification de réception a lieu quand
  même, par une lecture ponctuelle qui ne modifie pas ce réglage.
- Le téléphone reçoit d'autres SMS pendant l'attente : seul le SMS de test (même émetteur,
  même texte, envoyé après le début de l'essai) est reconnu.
- Setup relancé plusieurs fois : le SMS de test est proposé à chaque setup complet (l'utilisateur
  répond « n » pour le passer).

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: Dans un terminal (hors `--json`), quand `phone.number` n'est pas réglé et que le
  téléphone fournit un numéro valide, setup MUST le proposer avec `[O/n]` (Entrée = oui) et
  l'enregistrer dans `phone.number` si l'utilisateur accepte.
- **FR-002**: Si l'utilisateur refuse le numéro proposé, ou si le téléphone n'en fournit pas,
  setup MUST demander de le taper ; une saisie invalide MUST afficher la raison et reposer la
  question ; Entrée sans rien taper MUST passer la question.
- **FR-003**: Le numéro tapé MUST suivre la validation existante de `phone.number` (numéro local
  accepté avec l'indicatif du pays) et être enregistré au même format que `bsms config set`.
- **FR-004**: La question du numéro MUST venir après celle de l'indicatif du pays, pour que les
  numéros locaux soient acceptés.
- **FR-005**: Quand le numéro reste non réglé à la fin d'un setup en terminal, le rapport MUST
  afficher un avertissement avec la commande `bsms config set phone.number …` ; cet avertissement
  MUST NOT rendre l'installation incomplète (code de sortie inchangé).
- **FR-006**: Setup MUST NOT poser de question ni rien enregistrer sur le numéro quand
  `phone.number` est déjà réglé, avec `--json` ou hors terminal.
- **FR-007**: À la fin d'un setup complet, en terminal, hors `--json`, avec `phone.number`
  réglé, setup MUST proposer « Envoyer un SMS de test à <numéro> ? [O/n] ».
- **FR-008**: Si accepté, setup MUST envoyer le texte « Test appairage bsms » à `phone.number`
  par le même chemin qu'un envoi normal, puis afficher le résultat de l'envoi.
- **FR-009**: Après un envoi réussi, setup MUST chercher le SMS de test parmi les messages reçus
  du téléphone pendant au plus 60 secondes, avec une indication d'attente, même si la réception
  est désactivée, sans modifier `inbox.enabled`.
- **FR-010**: Setup MUST afficher « ✓ SMS de test accepté par le téléphone » et « ✓ Réception du SMS de test »,
  ou un avertissement avec la cause ; un échec du test MUST NOT rendre l'installation incomplète.
- **FR-011**: Setup MUST NOT envoyer de SMS sans réponse positive explicite (touche ou Entrée),
  ni avec `--json`, hors terminal, setup incomplet ou numéro non réglé.
- **FR-012**: Si le test est refusé ou n'a pas eu lieu, la suggestion `bsms send … "Test
  appairage bsms"` MUST rester affichée comme aujourd'hui.
- **FR-013**: Le SMS de test MUST être envoyé comme un `bsms send` direct (pas de file, pas
  d'historique d'envoi) ; un résultat inconnu MUST NOT être relancé. La vérification de réception
  MUST NOT enregistrer ni marquer le SMS reçu : `serve` ou `bsms inbox fetch` le relèvent ensuite
  comme n'importe quel SMS, seulement si la réception est activée ; il reste non lu sur le téléphone.
- **FR-014**: Les questions MUST utiliser la réponse en une touche existante ; Ctrl+C MUST
  abandonner proprement.
- **FR-015**: Dans un terminal, chaque étape de setup qui attend le téléphone ou Bluetooth MUST
  afficher l'indicateur animé commun de bsms, remplacé par le résultat de l'étape ; la
  vérification de l'installation MUST en avoir un jusqu'à l'affichage de la liste.
- **FR-016**: Setup MUST NOT écrire d'animation hors terminal ni avec `--json`, ni en faire
  tourner pendant qu'une question attend une réponse.
- **FR-017**: La documentation (README, aide de setup) MUST décrire le numéro guidé, le SMS de
  test et les animations.

### Key Entities

- **Numéro du téléphone** (`phone.number`) : numéro international de l'émetteur ; source
  proposée : le téléphone, sinon la saisie.
- **SMS de test** : texte fixe « Test appairage bsms », envoyé au téléphone lui-même ;
  reconnu à la réception par l'émetteur, le texte et l'heure d'envoi.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Après un premier setup complet en terminal où l'utilisateur garde le numéro
  proposé, `bsms about` affiche le numéro masqué, sans aucune commande `config` tapée.
- **SC-002**: Un utilisateur termine setup, numéro et SMS de test compris, en appuyant
  uniquement sur Entrée quand le téléphone fournit son numéro.
- **SC-003**: Le résultat du SMS de test (reçu ou non) est connu en moins de 90 secondes après
  la réponse oui.
- **SC-004**: Aucun SMS n'est envoyé par setup sans réponse positive, dans 100 % des cas
  (`--json`, hors terminal, refus).
- **SC-005**: Aucune étape de setup de plus d'une seconde ne reste sans indication visible dans
  un terminal ; aucune séquence d'animation n'apparaît dans une sortie redirigée.
- **SC-006**: Résultat identique sous KDE, un autre bureau et une session SSH sans bureau.

## Assumptions

- Le téléphone sait s'envoyer un SMS à lui-même (cas usuel des opérateurs) ; sinon
  l'avertissement de réception non retrouvée s'applique.
- L'envoi d'un SMS peut être facturé : la question est explicite, mais la réponse par défaut
  est oui (choix de l'utilisateur, #68).
- La lecture ponctuelle des messages reçus utilise l'accès aux messages déjà vérifié par setup.
- Délai d'attente de réception : 60 secondes.
- Les animations reprennent l'indicateur existant des autres commandes ; les lignes de
  vérification ne sont pas retardées artificiellement pour l'effet.
- Hors périmètre : `bsms send "texte"` vers soi-même (#72, seconde partie), service systemd (#70).
