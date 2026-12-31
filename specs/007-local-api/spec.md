# Feature Specification: API locale d'envoi de SMS (`bsms serve`)

**Feature Branch**: `007-local-api`

**Created**: 2026-12-31

**Status**: Draft

**Input**: User description: "je voudrais avoir un mode local où j'expose l'envoi de SMS via une API
locale ; l'API utilise derrière la gestion de file. HTTP, accessible par défaut ABSOLUMENT
seulement depuis ma machine ; compatible SMS Gateway for Android ; Swagger ; le poll tourne en
tâche de fond ; la CLI partage la file avec serve sans passer par HTTP. Démo : envoyer un SMS à
Adrien avec httpie."

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Envoyer un SMS par une requête HTTP (Priority: P1)

L'utilisateur lance `bsms serve`. Depuis sa machine, un script ou un outil (httpie, curl, client
« SMS Gateway for Android ») envoie une requête de création de message avec un texte et un ou
plusieurs destinataires (numéro, alias ou groupe). Le SMS est mis en file, la réponse arrive
aussitôt avec l'identifiant du message, et le traitement de fond l'envoie dès que possible.

**Why this priority**: c'est la demande ; c'est aussi la démo attendue (httpie vers Adrien).

**Independent Test**: base jetable, téléphone simulé : une requête de création → réponse
« acceptée » avec un identifiant ; quelques instants plus tard, le SMS est « envoyé » dans
`bsms queue history`, sans autre commande.

**Acceptance Scenarios**:

1. **Given** `bsms serve` lancé et un téléphone joignable, **When** un client envoie un message
   valide, **Then** il reçoit une réponse « acceptée » avec l'identifiant et l'état « en attente »
   par destinataire, et le SMS part sans attendre l'intervalle de la boucle.
2. **Given** un destinataire ambigu, introuvable ou invalide, **When** le client envoie le message,
   **Then** la requête est refusée en entier (aucun SMS mis en file) avec une erreur lisible
   indiquant quel destinataire pose problème et quoi faire.
3. **Given** un téléphone injoignable, **When** le client envoie un message valide, **Then** il est
   accepté, reste en file, et part automatiquement à une passe suivante.
4. **Given** un client qui renvoie la même requête avec le même identifiant client, **When** le
   message existe déjà, **Then** aucun SMS n'est remis en file : la réponse le signale (conflit)
   ou renvoie le message existant, sans doublon.

---

### User Story 2 - Suivre l'état d'un message (Priority: P1)

Le client interroge l'état d'un message par son identifiant : état global et état par
destinataire (en attente, accepté par le téléphone, rejeté, expiré, résultat inconnu).

**Why this priority**: un script doit savoir si son SMS est parti sans lire la base.

**Independent Test**: créer un message, le faire traiter par le téléphone simulé, interroger son
état : chaque destinataire porte l'état réel de la file.

**Acceptance Scenarios**:

1. **Given** un message traité, **When** le client demande son état, **Then** il obtient l'état par
   destinataire, cohérent avec `bsms queue history`.
2. **Given** un SMS au résultat inconnu, **When** le client demande l'état, **Then** l'état
   n'est présenté ni comme un succès ni comme un échec à relancer, et précise de ne pas renvoyer.
3. **Given** un identifiant inconnu, **When** le client demande l'état, **Then** réponse « introuvable ».

---

### User Story 3 - Démon unique avec traitement de fond (Priority: P1)

`bsms serve` est un seul processus qui expose l'API et traite la file en continu (comme
`queue poll --watch`), y compris les SMS déposés par la CLI. Il s'arrête proprement sur
Ctrl+C ou SIGTERM et peut tourner comme service utilisateur.

**Why this priority**: règle « envoi dès que possible » (constitution, principe VI).

**Independent Test**: lancer `serve` sur base jetable, déposer un SMS avec `send --queue
--no-poll` : il part sans requête HTTP ; SIGTERM pendant l'attente → arrêt propre, code 0.

**Acceptance Scenarios**:

1. **Given** `serve` lancé, **When** des SMS sont déjà en attente au démarrage, **Then** une passe
   démarre aussitôt.
2. **Given** `serve` lancé, **When** l'utilisateur arrête le processus pendant un envoi, **Then**
   l'envoi en cours se termine ou est laissé dans un état sûr (jamais relancé s'il est inconnu),
   puis le processus s'arrête sans perte.
3. **Given** un `serve` déjà lancé, **When** l'utilisateur en lance un second sur la même base,
   **Then** le second refuse de démarrer avec un message clair.

---

### User Story 4 - La CLI cohabite avec `serve` (Priority: P2)

`serve` tourne. L'utilisateur lance `bsms send --queue` : la CLI met en file, réveille `serve`,
puis suit l'état de ses SMS jusqu'à `--timeout`, avec le même affichage et les mêmes codes de
sortie qu'aujourd'hui, sans lancer sa propre passe ni passer par HTTP.

**Why this priority**: décision de l'utilisateur (B) ; évite l'attente du verrou et les sorties en
code 4 trompeuses quand le service est actif.

**Independent Test**: `serve` simulé actif : `send --queue` rend la main dès que le SMS est
accepté par le téléphone (code 0) ; si `serve` n'avance pas avant `--timeout`, code 4.

**Acceptance Scenarios**:

1. **Given** `serve` actif, **When** l'utilisateur lance `send --queue`, **Then** le SMS part sans
   attendre l'intervalle de la boucle et la commande affiche le résultat réel.
2. **Given** `serve` absent, **When** l'utilisateur lance `send --queue`, **Then** le comportement
   de la v0.6.0 s'applique (passe dans la commande).

---

### User Story 5 - Découvrir l'API (Priority: P2)

L'utilisateur ou un outil récupère la description de l'API (OpenAPI 3.1) servie par `serve` et
l'explore dans une documentation interactive, sans Internet.

**Why this priority**: demande de l'utilisateur (« on aura le swagger ? »).

**Independent Test**: `serve` lancé, réseau coupé : la description et la documentation
interactive s'affichent et permettent d'essayer une requête.

**Acceptance Scenarios**:

1. **Given** `serve` lancé, **When** un client demande la description de l'API, **Then** il reçoit
   un document OpenAPI 3.1 valide décrivant toutes les routes.
2. **Given** `serve` lancé hors ligne, **When** l'utilisateur ouvre la documentation interactive,
   **Then** la documentation interactive (Swagger UI, embarquée dans le binaire) s'affiche
   entièrement et permet d'essayer une requête authentifiée.

---

### Edge Cases

- `serve --no-poll` : messages acceptés et laissés « en attente » ; ils partent par `queue poll`,
  `queue poll --watch` séparé, la passe d'un `send --queue` ou un redémarrage de `serve` sans l'option.
- Port déjà occupé → `serve` refuse de démarrer, message indiquant l'option pour changer de port.
- Requête sans identifiants ou avec de mauvais identifiants → refusée, sans détail utile à un attaquant.
- Texte vide, trop long (> 3 SMS), destinataires vides ou en double → requête refusée en entier.
- Groupe en destinataire → un SMS par membre (sans doublon de numéro), comme `send`.
- Corps de requête invalide ou trop gros → refusé, sans planter le service.
- Plusieurs téléphones appairés sans téléphone par défaut → message accepté, reste en file ; l'état
  et le journal indiquent quoi faire (`--device` au lancement de `serve`).
- Requêtes en rafale → toutes mises en file ; un seul envoi à la fois vers le téléphone.
- Base verrouillée par une autre commande `bsms` → la requête attend brièvement puis échoue proprement.
- Champs « SMS Gateway » non gérés (accusé de réception, carte SIM, message de données) → ignorés
  ou refusés selon le cas, documentés.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: `bsms serve` MUST exposer une API HTTP permettant de créer un message (texte +
  destinataires) et d'en lire l'état ; un message accepté MUST être enregistré dans la file avant
  la réponse.
- **FR-002**: Par défaut, `serve` MUST écouter uniquement sur la boucle locale (IPv4 et IPv6) ;
  aucune requête venant d'une autre machine ne doit pouvoir l'atteindre. Aucune option ne permet
  d'écouter sur une autre adresse ; seul le port est réglable.
- **FR-003**: Les routes et formats de création et de lecture de message MUST être compatibles avec
  l'API locale de « SMS Gateway for Android », de sorte que ses clients officiels fonctionnent en
  changeant seulement l'adresse et les identifiants.
- **FR-004**: En plus des numéros, les destinataires MUST accepter les alias et groupes du carnet,
  résolus avec exactement les règles de `send` (principe III) ; un destinataire non résolu refuse
  toute la requête.
- **FR-005**: Toute requête (hors description de l'API et état de santé) MUST être authentifiée.
  Les identifiants sont générés au premier lancement s'ils n'existent pas, stockés localement avec
  les mêmes protections que la base (principe II), et affichables par l'utilisateur.
- **FR-006**: Un identifiant de message fourni par le client MUST empêcher la double mise en file
  du même message.
- **FR-007**: Les états exposés MUST refléter la file : en attente, accepté par le téléphone (jamais
  « livré »), rejeté, expiré, résultat inconnu ; un résultat inconnu MUST NOT inviter à renvoyer.
- **FR-008**: Priorité et durée de validité MUST être réglables par requête, avec les mêmes
  valeurs par défaut que `send --queue`.
- **FR-009**: `serve` MUST traiter la file en continu dans le même processus, être réveillé à chaque
  nouveau message (API ou CLI) et lancer une passe au démarrage s'il reste des SMS.
- **FR-009b**: `serve --no-poll` (choix explicite, principe VI) MUST exposer l'API sans rien envoyer :
  les messages restent en file ; un avertissement au démarrage et l'état de santé MUST l'indiquer.
  Dans ce mode, `send --queue` MUST faire sa propre passe au lieu de réveiller `serve`.
- **FR-010**: Un seul `serve` MUST tourner par base ; un SMS MUST NOT être envoyé deux fois, même
  avec la CLI ou `queue poll` lancés en parallèle.
- **FR-011**: Quand `serve` tourne, `send --queue` MUST le réveiller et suivre l'état de ses SMS
  jusqu'à `--timeout`, avec les sorties et codes de sortie actuels, sans connexion HTTP.
- **FR-012**: `serve` MUST servir sa description OpenAPI 3.1 et une documentation consultable hors
  ligne (voir US5).
- **FR-013**: Les journaux de `serve` MUST NOT contenir de numéro, d'alias, de nom ni de texte de
  SMS (principe II) ; les réponses à une requête authentifiée peuvent les contenir.
- **FR-014**: Les erreurs MUST être des réponses structurées avec un message en français indiquant
  quoi faire ; `serve` MUST suivre les codes de sortie existants (2 usage, 1 échec au démarrage).
- **FR-015**: Le README MUST décrire `serve`, l'API, l'authentification, le service utilisateur et
  un exemple httpie et curl ; `queue poll --watch` reste disponible.

### Key Entities

- **Message API** : demande d'un client ; identifiant (fourni ou généré), texte, destinataires
  demandés, priorité, validité, date ; regroupe un SMS en file par numéro résolu.
- **SMS en file** : inchangé (`#n`), rattaché à son message API.
- **Identifiants d'accès** : nom d'utilisateur et mot de passe locaux de l'API.
- **Instance `serve`** : processus unique par base, réveillable par la CLI.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Avec un téléphone joignable, un SMS envoyé par une seule requête httpie est accepté
  par le téléphone en moins de 10 s, sans autre commande.
- **SC-002**: 0 connexion acceptée depuis une autre machine avec la configuration par défaut.
- **SC-003**: Un client officiel « SMS Gateway for Android » crée et suit un message en ne changeant
  que l'adresse et les identifiants.
- **SC-004**: 0 SMS envoyé en double sur 100 requêtes rejouées avec le même identifiant client, ou
  lancées en parallèle de la CLI.
- **SC-005**: Aucun journal de `serve` ne contient de numéro, d'alias ni de texte de SMS.
- **SC-006**: La documentation interactive et la description de l'API s'ouvrent sans Internet.

## Clarifications

### Session 2026-12-31

- Q: Une option peut-elle autoriser l'écoute sur le réseau local ? → A: non, boucle locale uniquement, seul le port est réglable.
- Q: Quelle documentation interactive ? → A: Swagger UI embarquée dans le binaire, servie hors ligne.
- Q: Faut-il `serve --no-poll` ? → B: oui, en opt-in (API seule) ; par défaut `serve` envoie dès que possible.

## Assumptions

- La constitution doit être amendée avant le plan : le principe I interdit d'ouvrir un port ; il
  sera assoupli pour `bsms serve` lancé explicitement, sur la boucle locale.
- Port par défaut 8080 (celui de SMS Gateway for Android), modifiable par option.
- Authentification « Basic » comme SMS Gateway for Android ; pas de TLS sur la boucle locale.
- Les webhooks (`sms:received`) et la réception de SMS relèvent d'une fonctionnalité ultérieure.
- La CLI n'est jamais cliente HTTP de `serve` et ne le démarre jamais (décision B).
- Un exemple d'unité systemd utilisateur est fourni dans le README, non installé automatiquement.
- La démo réelle (SMS à Adrien) est manuelle et soumise à l'accord explicite de l'utilisateur
  (principe IV) ; les exemples du dépôt n'utilisent que des numéros fictifs.
