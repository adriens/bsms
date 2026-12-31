# Feature Specification: Page d'accueil et tableau de bord web de `bsms serve`

**Feature Branch**: `010-web-dashboard`

**Created**: 2026-12-31

**Status**: Draft

**Input**: User description: "quand je clique sur http://[::1]:8080/ après avoir lancé bsms serve
je me prends une 404 ; je veux une page belle et cool htmx avec des liens vers la doc, le dépôt…
Dans le front web embarqué, propose-moi un dashboard de suivi de l'activité des SMS élégant, à
base de htmx, voire qui utilise les données exposées via OTel." Choix retenu (A) : un jeu de
mesures interne unique alimente le tableau de bord dès maintenant ; le futur export
OpenTelemetry (fonctionnalité distincte) publiera ces mêmes mesures.

## Clarifications

### Session 2026-12-31

- Q: Les mesures doivent-elles être lisibles par une machine dès maintenant (point d'accès dédié) ? → A: Non ; les mesures restent internes, le tableau de bord expose un résumé JSON sur la même adresse (en-tête `Accept: application/json`), authentifié ; pas de `/metrics`.
- Q: Faut-il pouvoir lancer `serve` sans l'accueil ni le tableau de bord ? → A: Non ; les pages sont toujours servies, sans option ni réglage.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Ouvrir l'adresse de `serve` et savoir où l'on est (Priority: P1)

L'utilisateur lance `bsms serve` et ouvre l'adresse affichée (`http://127.0.0.1:8080/` ou
`http://[::1]:8080/`) dans son navigateur. Au lieu d'une erreur 404, il voit une page d'accueil
aux couleurs de bsms (logo, version) qui indique l'état du service (envoi actif ou en pause,
nombre de SMS en attente) et donne des liens vers la documentation interactive de l'API, la
spécification OpenAPI, l'état de santé, le tableau de bord et le dépôt du projet.

**Why this priority**: c'est le premier contact avec `serve` dans un navigateur ; la 404
actuelle donne l'impression que le service ne marche pas.

**Independent Test**: lancer `serve`, ouvrir `/` sans identifiants : la page s'affiche avec la
version, l'état et des liens qui mènent tous à une page existante.

**Acceptance Scenarios**:

1. **Given** `serve` actif, **When** l'utilisateur ouvre `/` sans identifiants, **Then** la page
   d'accueil s'affiche avec le logo, la version, l'état de l'envoi et le nombre de SMS en
   attente, et des liens vers la documentation, la spécification, la santé, le tableau de bord
   et le dépôt.
2. **Given** la page d'accueil ouverte, **When** un SMS est mis en file, **Then** le nombre de SMS
   en attente se met à jour seul en quelques secondes, sans recharger la page.
3. **Given** `serve --no-poll`, **When** l'utilisateur ouvre `/`, **Then** la page indique que
   l'envoi est désactivé et que les messages restent en file.
4. **Given** une adresse inconnue (`/nimporte`), **When** l'utilisateur l'ouvre, **Then** il obtient
   toujours une erreur 404, avec un lien de retour vers l'accueil.

---

### User Story 2 - Suivre l'activité d'un coup d'œil (Priority: P1)

Depuis l'accueil, l'utilisateur ouvre le tableau de bord et s'identifie (mêmes identifiants que
l'API). Il voit l'état du téléphone et de l'envoi, puis des chiffres clés : SMS en attente,
envoyés, rejetés, au résultat inconnu, expirés et en DLQ, sur les dernières 24 heures, avec
l'écart par rapport aux 24 heures précédentes. Les chiffres se mettent à jour seuls.

**Why this priority**: c'est le cœur de la demande : savoir si tout part bien sans ouvrir de
terminal.

**Independent Test**: avec une base de test contenant des SMS dans chaque état, ouvrir le
tableau de bord : chaque chiffre correspond au décompte attendu ; envoyer un SMS par l'API : les
chiffres changent en quelques secondes.

**Acceptance Scenarios**:

1. **Given** `serve` actif, **When** l'utilisateur ouvre le tableau de bord sans identifiants,
   **Then** l'accès est refusé et le navigateur demande les identifiants de l'API.
2. **Given** les bons identifiants, **When** le tableau de bord s'affiche, **Then** il montre
   l'état de l'envoi (actif, en pause entre deux envois, en attente de SMS, téléphone
   injoignable avec le délai avant le prochain essai, désactivé) et les six chiffres clés.
3. **Given** le tableau de bord ouvert, **When** un SMS passe de « en attente » à « envoyé »,
   **Then** les deux chiffres concernés changent sans recharger la page.
4. **Given** 12 SMS envoyés ces 24 dernières heures et 8 les 24 heures précédentes, **When** le
   tableau de bord s'affiche, **Then** la carte « envoyés » indique 12 et une hausse de 4.

---

### User Story 3 - Voir la file et l'activité récente (Priority: P2)

Sous les chiffres, l'utilisateur voit la file dans l'ordre d'envoi (rang, identifiant,
priorité en couleur, ancienneté, échéance), un histogramme de l'activité heure par heure sur
24 heures (envoyés, rejetés ou inconnus, expirés) et un fil des derniers événements (envoyé,
rejeté, expiré, connexion impossible, téléphone de retour…) avec leur niveau d'importance, le
plus récent en haut. Le fil s'enrichit en direct.

**Why this priority**: utile pour comprendre un problème (rafale de rejets, téléphone perdu),
mais les chiffres clés suffisent au suivi courant.

**Independent Test**: avec une base de test, vérifier l'ordre de la file, les barres de
l'histogramme et l'arrivée d'un nouvel événement dans le fil après un envoi simulé.

**Acceptance Scenarios**:

1. **Given** trois SMS en attente de priorités low, urgent et high, **When** la file s'affiche,
   **Then** l'ordre est urgent, high, low, avec les rangs 1, 2, 3.
2. **Given** des SMS terminés à différentes heures, **When** l'histogramme s'affiche, **Then**
   chaque heure montre le nombre d'envois, d'échecs et d'expirations correspondant, et survoler
   une barre donne les valeurs exactes.
3. **Given** le tableau de bord ouvert, **When** un SMS est rejeté, **Then** une ligne « rejeté »
   de niveau avertissement apparaît en haut du fil en quelques secondes.
4. **Given** plus de 50 événements, **When** le fil s'affiche, **Then** seuls les 50 plus récents
   sont gardés à l'écran.

---

### User Story 4 - Changer de période (Priority: P3)

L'utilisateur bascule les chiffres et l'histogramme entre « 24 heures » (barres horaires) et
« 7 jours » (barres journalières).

**Why this priority**: confort ; la vue 24 heures couvre l'essentiel.

**Independent Test**: basculer sur « 7 jours » : les chiffres et l'histogramme couvrent 7 jours
et la comparaison porte sur les 7 jours précédents.

**Acceptance Scenarios**:

1. **Given** le tableau de bord en vue 24 heures, **When** l'utilisateur choisit « 7 jours »,
   **Then** les chiffres et l'histogramme passent à 7 jours, et le choix est conservé dans
   l'adresse de la page (lien partageable, rechargement).

---

### Edge Cases

- Base vide : les chiffres valent 0, l'histogramme montre un axe vide et un message « aucune
  activité sur la période », la file indique « file vide ».
- Historique plus court que la période (purge après la durée de conservation, réglage `retention`, 30 jours par défaut) : la
  page signale que les données antérieures à la durée de conservation ne sont pas disponibles.
- `serve` arrêté pendant que la page est ouverte : la page affiche « service injoignable » et
  reprend seule quand `serve` revient, sans recharger.
- Identifiants changés (`bsms config set api.password`) puis `serve` relancé : le navigateur
  redemande les identifiants.
- File très longue (plus de 100 SMS) : seuls les 100 premiers dans l'ordre d'envoi sont listés,
  avec le total.
- Navigateur sans JavaScript : la page d'accueil et le tableau de bord s'affichent quand même,
  à jour au moment du chargement, sans rafraîchissement automatique.
- Thème clair ou sombre du système : la page suit la préférence du navigateur.
- Plusieurs onglets ouverts : chacun reçoit les mises à jour.
- Fuseau horaire : les heures affichées sont celles de la machine qui fait tourner `serve`.

## Requirements *(mandatory)*

### Functional Requirements

**Page d'accueil**

- **FR-001**: `serve` MUST répondre à l'adresse racine (`/`) par une page d'accueil, sans
  authentification.
- **FR-001a**: L'accueil et le tableau de bord MUST être toujours servis par `serve` ; aucune
  option ni aucun réglage ne les désactive.
- **FR-002**: La page d'accueil MUST afficher le logo, la version, l'état de l'envoi et le nombre
  de SMS en attente, et rien de plus que ce qu'expose déjà l'état de santé public.
- **FR-003**: La page d'accueil MUST offrir des liens vers la documentation interactive, la
  spécification OpenAPI, l'état de santé, le tableau de bord et le dépôt du projet.
- **FR-004**: Une adresse inconnue MUST continuer de répondre 404 ; dans un navigateur, la page
  d'erreur MUST proposer un lien vers l'accueil.

**Tableau de bord**

- **FR-005**: Le tableau de bord MUST exiger les identifiants de l'API (`api.user`,
  `api.password`) ; sans eux, l'accès MUST être refusé.
- **FR-006**: Le tableau de bord MUST afficher l'état du téléphone et de l'envoi : actif, en pause
  entre deux envois, en attente de SMS, téléphone injoignable (avec le délai avant le prochain
  essai), désactivé.
- **FR-007**: Le tableau de bord MUST afficher, pour la période choisie, le nombre de SMS
  envoyés, rejetés, au résultat inconnu et expirés, avec l'écart par rapport à la période
  précédente de même durée, ainsi que le nombre actuel de SMS en attente et en DLQ.
- **FR-008**: Le tableau de bord MUST afficher la file dans l'ordre d'envoi réel (le même que
  celui de la console), avec rang, identifiant, priorité, ancienneté et échéance, limitée aux 100
  premiers SMS avec le total.
- **FR-009**: Le tableau de bord MUST afficher un histogramme de l'activité par heure (24 heures)
  ou par jour (7 jours), séparant envoyés, échecs (rejetés et inconnus) et expirés.
- **FR-010**: Le tableau de bord MUST afficher les 50 derniers événements de la file, avec leur
  heure, leur niveau (information, avertissement, erreur — le même que celui du journal de
  `serve`) et leur cause quand il y en a une.
- **FR-011**: Les chiffres, l'état et la file MUST se mettre à jour sans recharger la page, au
  plus 3 secondes après un changement ; les nouveaux événements MUST apparaître au plus
  3 secondes après avoir eu lieu.
- **FR-012**: Le tableau de bord MUST être en lecture seule : aucune action (annuler, rejouer,
  purger, envoyer) n'y est possible.

**Confidentialité et fonctionnement local**

- **FR-013**: Les pages, fragments et réponses de l'accueil et du tableau de bord MUST NOT
  contenir de numéro, d'alias, de nom de contact, de texte de SMS ni d'identifiant de message
  fourni par un client de l'API ; seul le numéro interne du SMS (`#12`) est affiché.
- **FR-014**: Les pages MUST fonctionner sans accès à Internet : toutes leurs ressources (styles,
  scripts, polices, images) MUST être servies par `bsms` lui-même, sans appel à un service tiers.
- **FR-015**: Les ressources tierces embarquées MUST être accompagnées de leur licence et de leur
  version.
- **FR-016**: Les pages MUST rester lisibles sans JavaScript (contenu à jour au chargement) et
  suivre le thème clair ou sombre du navigateur.

**Mesures**

- **FR-017**: Les chiffres du tableau de bord MUST provenir d'un jeu unique de mesures nommées et
  documentées (nom, signification, unité, dimensions), sans numéro, texte ni identifiant de
  contact dans les dimensions, conçu pour être réutilisé tel quel par le futur export
  d'observabilité.
- **FR-017a**: Le tableau de bord MUST aussi répondre en JSON (même adresse, demande
  `application/json`, mêmes identifiants) avec l'état, les chiffres de la période et leur écart ;
  aucun point d'accès dédié aux mesures (`/metrics`) n'est ajouté dans cette fonctionnalité.
- **FR-018**: Le décompte des SMS par état MUST être identique, pour une même période, entre le
  tableau de bord, `bsms queue` et l'API.

**Documentation**

- **FR-019**: Le README MUST présenter l'accueil, le tableau de bord, leur accès et la liste des
  mesures.

### Key Entities

- **Mesure**: indicateur nommé et documenté (par exemple SMS envoyés, SMS en attente, durée
  d'envoi), avec son unité et ses dimensions autorisées (file, priorité, état, cause d'échec).
- **Instantané d'activité**: valeurs des mesures sur une période (24 heures ou 7 jours), avec la
  période précédente pour la comparaison.
- **Événement de file**: fait horodaté (envoyé, rejeté, expiré, connexion impossible, téléphone de
  retour…) avec niveau, file, identifiant de SMS, priorité et cause, sans destinataire ni texte.
- **État du service**: version, état de l'envoi et du téléphone, prochain essai éventuel.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Ouvrir l'adresse affichée par `serve` mène à une page utile dans 100 % des cas
  (plus de 404 sur `/`), et chaque lien de l'accueil aboutit.
- **SC-002**: Un utilisateur sait en moins de 5 secondes, à la vue du tableau de bord, si l'envoi
  fonctionne et combien de SMS attendent.
- **SC-003**: Après un envoi, un rejet ou une mise en file, la page reflète le changement en
  3 secondes au plus, sans action de l'utilisateur.
- **SC-004**: Le tableau de bord s'affiche en moins de 1 seconde avec 10 000 SMS dans
  l'historique.
- **SC-005**: Aucune réponse de l'accueil ou du tableau de bord ne contient de numéro, d'alias, de
  nom ou de texte de SMS, vérifié automatiquement avec des données de test.
- **SC-006**: Les pages fonctionnent machine déconnectée d'Internet, sans aucune requête vers
  une autre adresse que celle de `serve`.
- **SC-007**: Pour une même période, les décomptes affichés sont égaux à ceux de `bsms queue`.

## Assumptions

- Accès local uniquement, comme toute l'API (127.0.0.1 et ::1) ; l'accueil ne montre que ce que
  la santé publique montre déjà, d'où l'absence d'authentification sur `/`.
- L'authentification du tableau de bord réutilise celle de l'API (le navigateur la demande et la
  garde pour la session) ; pas de comptes ni de rôles distincts.
- Le tableau de bord est disponible seulement quand `serve` tourne ; la console (`bsms console`)
  reste l'outil du terminal.
- L'historique disponible est limité par la purge automatique (réglage `retention`, 30 jours par
  défaut), suffisant pour 24 heures et 7 jours.
- Les événements du fil sont ceux produits par la passe de `serve` depuis son démarrage, complétés
  au chargement par les fins de SMS récentes enregistrées en base.
- Un seul utilisateur, sur sa machine : quelques onglets ouverts au plus.

## Out of Scope

- Export OpenTelemetry (traces, métriques, journaux) : fonctionnalité distincte, qui réutilisera
  les mesures définies ici et demande un amendement du principe I (télémétrie).
- Actions depuis le navigateur (envoyer, annuler, rejouer, purger, changer une priorité).
- Gestion des contacts et des groupes dans le navigateur.
- Accès depuis une autre machine, comptes multiples, HTTPS.
- Alertes et notifications (courriel, bureau).
- Point d'accès de mesures pour outils externes (`/metrics`, Prometheus) : à décider avec l'export
  d'observabilité.
