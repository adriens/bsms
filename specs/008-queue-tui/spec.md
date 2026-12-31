# Feature Specification: Console interactive de la file (`bsms tui`, façon k9s)

**Feature Branch**: `008-queue-tui`

**Created**: 2026-12-31

**Status**: Draft

**Input**: User description: "le TUI qui permet de suivre/manager la file sur le mode k9s"

## Clarifications

### Session 2026-12-31

- Q: Sans `serve` actif, que fait la console après un rejeu ? → A: une passe unique aussitôt
  (comme `send --queue`), plus la touche de passe manuelle.
- Q: Périmètre de la console ? → A: la file seulement (file, historique, DLQ + actions) ; l'envoi
  en masse CSV fera l'objet d'une fonctionnalité distincte (009).

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Suivre la file en direct (Priority: P1)

L'utilisateur lance `bsms tui` dans un terminal. Un écran plein terminal affiche la file
« default » sous forme de tableau (SMS, priorité, destinataire, texte abrégé, soumission,
échéance, état), mis à jour en continu sans action de sa part : un SMS mis en file par la CLI ou
par l'API apparaît, un SMS envoyé change d'état puis quitte la vue « en attente ». Un bandeau
indique l'état du traitement de la file (`bsms serve` actif avec envoi, actif sans envoi, ou
aucun traitement) et les compteurs (en attente, en cours, envoyés, DLQ).

**Why this priority**: c'est le cœur de la demande (« suivre la file ») et la base des autres
histoires.

**Independent Test**: base jetable avec quelques SMS ; lancer la console, mettre un SMS en file
depuis un autre terminal (`--no-poll`) : il apparaît en moins de 2 s sans touche pressée.

**Acceptance Scenarios**:

1. **Given** une file avec des SMS en attente, **When** l'utilisateur lance la console, **Then**
   il voit les SMS triés dans l'ordre d'envoi (priorité puis ancienneté), et les compteurs.
2. **Given** la console ouverte, **When** un SMS est mis en file, envoyé, rejeté ou annulé par un
   autre processus, **Then** la vue reflète le changement en moins de 2 s.
3. **Given** la console ouverte, **When** l'utilisateur appuie sur `q` ou Ctrl-C, **Then** elle se
   ferme, le terminal retrouve son état, et le code de sortie est 0.
4. **Given** une sortie qui n'est pas un terminal, **When** l'utilisateur lance la console,
   **Then** elle refuse avec une erreur d'usage (code 2) qui propose `bsms queue list`.

---

### User Story 2 - Naviguer entre les vues, filtrer, voir le détail (Priority: P1)

Comme dans k9s, l'utilisateur passe d'une vue à l'autre par des commandes courtes (`:` puis le
nom, ou un raccourci) : file en attente, historique, DLQ. Il déplace la sélection au clavier
(flèches, `j`/`k`), filtre la vue par texte (`/` : destinataire, alias, groupe), et ouvre le
détail d'un SMS (Entrée) : texte complet, numéro, nom, alias, groupe, tentatives, dernière
erreur, appareil, dates, message API d'origine, lien de rejeu. Échap revient en arrière. `?`
affiche l'aide des touches de la vue courante.

**Why this priority**: sans navigation ni détail, la console n'est qu'un `queue list` animé.

**Independent Test**: base jetable avec des SMS dans chaque état : chaque vue montre les bons
SMS ; un filtre réduit la liste ; le détail affiche le texte complet.

**Acceptance Scenarios**:

1. **Given** la vue file, **When** l'utilisateur tape `:dlq` (ou son raccourci), **Then** la vue
   DLQ s'affiche avec ses SMS rejetés, au résultat inconnu et expirés, et sa cause.
2. **Given** une vue, **When** l'utilisateur tape `/` puis « famille », **Then** seuls les SMS dont
   le destinataire, l'alias ou le groupe contient « famille » restent, et le filtre est rappelé
   dans le bandeau ; Échap l'efface.
3. **Given** un SMS sélectionné, **When** l'utilisateur appuie sur Entrée, **Then** le détail
   s'affiche, y compris pour un SMS qui change d'état pendant la consultation (mise à jour).
4. **Given** une vue longue, **When** l'utilisateur fait défiler, **Then** la sélection reste
   visible et la position (n/N) est affichée.

---

### User Story 3 - Agir sur un SMS (Priority: P2)

Depuis la vue, l'utilisateur agit sur le SMS sélectionné avec une touche, comme avec les
commandes `bsms queue` : annuler un SMS en attente, changer sa priorité, rejouer un SMS de la
DLQ, effacer un SMS terminé. Toute action destructive ou qui envoie demande une confirmation
explicite qui rappelle le destinataire (numéro et nom). Le résultat s'affiche dans une ligne
d'état ; une action impossible (SMS déjà parti, état incompatible) est refusée avec la raison.

**Why this priority**: « manager la file » ; vient après le suivi car les mêmes actions existent
déjà en CLI.

**Independent Test**: base jetable : annuler un SMS en attente → il passe « annulé » ; rejouer
un SMS rejeté → un nouveau SMS en attente apparaît ; refuser la confirmation → rien ne change.

**Acceptance Scenarios**:

1. **Given** un SMS en attente sélectionné, **When** l'utilisateur demande l'annulation et
   confirme, **Then** le SMS passe « annulé » ; s'il est parti entre-temps, l'action est refusée
   avec la raison et rien n'est modifié.
2. **Given** un SMS en attente, **When** l'utilisateur change sa priorité, **Then** l'ordre de la
   vue est mis à jour.
3. **Given** un SMS au résultat inconnu dans la DLQ, **When** l'utilisateur demande son rejeu,
   **Then** la confirmation avertit qu'il a peut-être déjà été reçu (risque de doublon) et exige
   une confirmation renforcée ; sans elle, rien n'est rejoué.
4. **Given** un SMS rejoué, **When** il est remis en file, **Then** il part dès que possible
   selon FR-012, et la console le montre.

---

### User Story 4 - Lancer le traitement de la file depuis la console (Priority: P3)

Quand aucun traitement n'est actif, la console le signale et l'utilisateur peut lancer une passe
(touche dédiée) ; la progression (connexion, envoi n/N, résultat) s'affiche dans le bandeau.

**Why this priority**: utile sans `serve`, mais `bsms queue poll` le fait déjà.

**Independent Test**: base jetable, téléphone simulé, pas de `serve` : la touche lance une passe,
les SMS passent « envoyé ».

**Acceptance Scenarios**:

1. **Given** aucun traitement actif et des SMS en attente, **When** l'utilisateur lance une passe,
   **Then** les SMS sont envoyés comme par `bsms queue poll`, la progression s'affiche, et la
   console reste utilisable.
2. **Given** `bsms serve` actif avec envoi, **When** l'utilisateur ouvre la console, **Then** la
   touche de passe est inutile et signalée comme telle (le traitement est déjà assuré).

---

### Edge Cases

- Base absente ou illisible : erreur claire au démarrage (code 1), pas d'écran vide.
- Base d'une version plus récente de bsms : même refus que les autres commandes.
- Terminal trop petit : la console affiche un message demandant d'agrandir, sans planter ;
  redimensionnement pris en compte à chaud.
- Texte de SMS avec emoji, retours à la ligne ou caractères larges : colonnes alignées, texte
  abrégé sur une ligne dans les tableaux, complet dans le détail.
- SMS qui change d'état entre l'affichage et l'action : l'action se fonde sur l'état réel en base
  au moment de l'action, jamais sur l'affichage.
- Milliers de SMS dans l'historique : la console reste fluide (pagination ou chargement par
  fenêtre) ; la purge automatique (`BSMS_RETENTION`) s'applique comme ailleurs.
- `TERM=dumb` ou terminal sans couleurs : affichage monochrome lisible.
- Plusieurs consoles ouvertes en même temps sur la même base : autorisé, chacune se met à jour.
- Interruption (SIGTERM, fermeture du terminal) : le terminal est restauré si possible ; aucune
  action en cours n'est laissée à moitié en base (transactions).

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: `bsms tui` MUST ouvrir une console plein terminal sur la file « default » de la base
  de `BSMS_DB` (même base que les autres commandes).
- **FR-002**: La console MUST refuser de démarrer hors terminal interactif, ou avec `--json`, par
  une erreur d'usage (code 2) suggérant `bsms queue list`/`history`/`dlq`.
- **FR-003**: La console MUST proposer au moins trois vues : file (en attente et en cours),
  historique (terminés), DLQ ; avec les mêmes colonnes et libellés que `queue list`, `queue
  history` et `queue dlq`.
- **FR-004**: Les vues MUST se mettre à jour seules, au plus 2 s après un changement en base, quel
  que soit le processus auteur (CLI, `serve`, autre console).
- **FR-005**: La console MUST afficher en permanence un bandeau : base, file, état du traitement
  (`serve` avec envoi / `serve` sans envoi / aucun), compteurs par état, filtre actif.
- **FR-006**: La navigation MUST se faire entièrement au clavier, avec des touches à la k9s :
  flèches et `j`/`k`, `g`/`G` (début/fin), Entrée (détail), Échap (retour), `/` (filtre), `:`
  (changer de vue), `?` (aide), `q` (quitter).
- **FR-007**: Le détail d'un SMS MUST afficher toutes ses informations connues (texte complet,
  numéro, nom, alias, groupe, priorité, état, tentatives, dernière erreur, appareil, dates de
  soumission, échéance et fin, message API d'origine, rejeu de / rejoué en).
- **FR-008**: Les actions MUST reprendre exactement les règles des commandes `bsms queue` :
  annuler (en attente seulement), changer la priorité (en attente seulement), rejouer (DLQ),
  effacer (terminé), avec les mêmes refus et messages.
- **FR-009**: Toute action qui modifie la file MUST demander confirmation en rappelant le
  destinataire (numéro, et nom quand il est connu) ; le rejeu d'un SMS au résultat inconnu MUST
  avertir du risque de doublon et exiger une confirmation renforcée (principe III).
- **FR-010**: Une action MUST être évaluée sur l'état en base au moment où elle s'exécute ; si
  l'état a changé, elle MUST être refusée avec la raison, sans rien modifier.
- **FR-011**: La console MUST NOT écrire de journal ; les messages d'état restent à l'écran.
- **FR-012**: Un SMS rejoué depuis la console MUST partir dès que possible (principe VI) : si un
  `bsms serve` avec envoi est actif, la console le laisse traiter ; sinon elle lance aussitôt une
  passe unique (comme `send --queue`), affichée dans le bandeau, puis rend la main. La passe
  manuelle (US4) reste disponible.
- **FR-013**: Le périmètre de la console MUST être la file seulement : vues file, historique et
  DLQ avec leurs actions. La rédaction d'un SMS et la gestion des contacts et groupes sont hors
  périmètre (restent dans la CLI).
- **FR-014**: La console MUST restaurer le terminal à sa fermeture (normale, Ctrl-C, SIGTERM).
- **FR-015**: La console MUST rester utilisable dès 80×24 et s'adapter au redimensionnement.
- **FR-016**: Le README et l'aide (`bsms tui --help`) MUST décrire les vues et les touches.

### Key Entities

- **Vue** : une liste de SMS (file, historique, DLQ) avec ses colonnes, son tri, son filtre et sa
  sélection.
- **SMS** : l'entité existante de la file (états pending, sending, sent, rejected, expired,
  unknown, cancelled), inchangée.
- **Action** : opération sur le SMS sélectionné (annuler, priorité, rejouer, effacer), avec
  confirmation et résultat.
- **État du traitement** : `serve` actif avec ou sans envoi, ou aucun ; lu sans perturber `serve`.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Un SMS mis en file ou changeant d'état apparaît dans la console en moins de 2 s, sans
  action de l'utilisateur.
- **SC-002**: L'utilisateur trouve, ouvre le détail et annule un SMS donné en moins de 10 s et en
  moins de 6 touches, sans quitter la console.
- **SC-003**: Aucune action ne modifie la file sans confirmation explicite, et aucun rejeu d'un
  SMS au résultat inconnu ne se fait sans avertissement de doublon (vérifié par tests).
- **SC-004**: La console reste fluide (réaction à une touche < 100 ms perçue) avec 10 000 SMS dans
  l'historique.
- **SC-005**: Après la fermeture, quel qu'en soit le moyen, le terminal est utilisable sans
  `reset`.
- **SC-006**: Les tests automatiques de la console n'utilisent ni téléphone, ni vraie base, ni vrai
  terminal (principe IV).

## Assumptions

- La commande s'appelle `bsms tui` ; un alias pourra être ajouté plus tard.
- La console lit et écrit directement la base partagée, comme la CLI (décision B de 007) : elle ne
  passe pas par l'API HTTP et ne démarre pas `serve` (principe I).
- Les libellés, couleurs et abréviations reprennent ceux de `queue list`/`history`/`dlq` et de
  l'affichage animé de 004.
- Une seule file (« default ») comme le reste de bsms ; pas de sélection de file.
- La console n'affiche des données personnelles qu'à l'écran de l'utilisateur qui l'a lancée
  (principe II : affichage du résultat demandé) et n'en écrit nulle part.
- Une bibliothèque d'interface terminal pourra être ajoutée ; elle sera justifiée dans le plan
  (principe V).
