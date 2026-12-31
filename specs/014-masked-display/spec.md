# Feature Specification: Mode masqué (affichage partiel des contacts pour démos et captures)

**Feature Branch**: `014-masked-display`

**Created**: 2027-01-01

**Status**: Draft

**Input**: User description: "je ferai prochainement une démo de tout mon cli : ce serait pratique,
pour le montage et même de manière générale, de ne pas montrer l'intégralité des infos des
contacts, tel que nom de famille et num de tel, juste de montrer un peu… tu vois l'idée ?"
Priorité retenue : avant la réception des SMS (013), car la démo est proche.

## Clarifications

### Session 2027-01-01

- Q: En mode masqué, faut-il cacher aussi le texte des SMS ? → A: Seulement le début reste
  lisible : les 20 premiers caractères, suivis de « … ».
- Q: En mode masqué, la sortie JSON (`--json`) et les réponses de l'API locale doivent-elles
  aussi être masquées ? → A: Non : le JSON et l'API restent toujours complets ; seul
  l'affichage destiné à un humain (texte, console, pages web) est masqué.
- Q: En mode masqué, que se passe-t-il quand on veut modifier un contact dans la console ? → A:
  La modification est bloquée ; un message invite à désactiver d'abord le masquage (touche de
  bascule).

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Filmer une démo du CLI sans exposer ses contacts (Priority: P1)

L'utilisateur prépare une vidéo de démonstration de bsms avec ses vraies données. Il active le
mode masqué une seule fois pour toute sa séance de terminal, puis enchaîne les commandes
(contacts, groupes, file d'attente, historique, envoi). Partout où un contact apparaît, il ne
voit que le prénom, l'initiale du nom de famille et un numéro partiellement caché : la vidéo
peut être publiée sans montage de floutage.

**Why this priority**: c'est le besoin exprimé, pour une démo prochaine ; sans lui, chaque
capture doit être floutée à la main.

**Independent Test**: avec une base de contacts fictifs, activer le mode masqué puis lancer
`contact list`, `contact show`, `group show`, `queue list`, `queue history` : aucun nom de
famille complet ni numéro complet n'apparaît ; sans le mode, l'affichage est inchangé.

**Acceptance Scenarios**:

1. **Given** un contact « Marie Dupont », +687000012, **When** l'utilisateur liste les contacts
   en mode masqué, **Then** il voit « Marie D. » et un numéro dont seuls l'indicatif et les deux
   derniers chiffres sont lisibles (ex. « +687 •••• 12 »).
2. **Given** le mode masqué activé pour la séance, **When** l'utilisateur lance n'importe quelle
   commande qui affiche des contacts ou des destinataires, **Then** il n'a rien à ajouter à chaque
   commande pour qu'elle soit masquée.
3. **Given** le mode masqué, **When** l'utilisateur envoie un SMS à un contact, **Then** l'envoi
   part vers le vrai numéro et la confirmation affichée est masquée.
4. **Given** le mode masqué non activé, **When** l'utilisateur lance les mêmes commandes,
   **Then** l'affichage est strictement identique à aujourd'hui.

---

### User Story 2 - Masquer la console plein écran (Priority: P1)

L'utilisateur montre la console (`bsms console`) : les listes et fiches de contacts, la file et
l'historique y sont masqués de la même façon. Il peut aussi basculer le masquage depuis la
console, pour montrer un écran masqué sans relancer la console.

**Why this priority**: la console est la partie la plus visuelle d'une démo.

**Independent Test**: lancer la console en mode masqué sur des données fictives et parcourir
chaque onglet ; utiliser la touche de bascule et constater le changement immédiat.

**Acceptance Scenarios**:

1. **Given** la console lancée en mode masqué, **When** l'utilisateur ouvre l'onglet des
   contacts ou une fiche, **Then** noms de famille, numéros et autres champs personnels sont
   masqués.
2. **Given** la console ouverte sans masquage, **When** l'utilisateur appuie sur la touche de
   bascule, **Then** tout l'affichage passe en masqué immédiatement, et l'indicateur « masqué »
   est visible en permanence.
3. **Given** le mode masqué, **When** l'utilisateur demande à modifier, créer ou supprimer un
   contact, **Then** aucun formulaire ne s'ouvre et un message l'invite à désactiver d'abord le
   masquage avec la touche de bascule.

---

### User Story 3 - Masquer le tableau de bord web (Priority: P2)

Lancé en mode masqué, `bsms serve` (ou `bsms demo`) masque les contacts sur les pages web, pour
une démonstration dans le navigateur. L'API locale, destinée aux scripts, reste complète.

**Why this priority**: utile pour une démo complète, mais le web affiche déjà peu de données
personnelles.

**Independent Test**: lancer `serve` en mode masqué avec des données fictives, ouvrir les pages
web : aucun nom de famille complet ni numéro complet ; appeler l'API : réponses complètes.

**Acceptance Scenarios**:

1. **Given** `serve` lancé en mode masqué, **When** l'utilisateur consulte une page web qui
   contient un destinataire, **Then** celui-ci est masqué.
2. **Given** `serve` lancé en mode masqué, **When** un script soumet un SMS via l'API, **Then**
   le SMS est envoyé normalement au vrai numéro et la réponse de l'API est complète.

---

### User Story 4 - Comprendre qu'on est en mode masqué (Priority: P3)

L'utilisateur sait toujours si l'affichage est masqué, pour ne pas confondre un numéro masqué
avec une erreur, et peut le vérifier.

**Why this priority**: confort ; évite les confusions pendant ou après une démo.

**Independent Test**: en mode masqué, chaque écran (console, web) affiche un indicateur ; la
commande de diagnostic indique l'état du mode.

**Acceptance Scenarios**:

1. **Given** le mode masqué, **When** l'utilisateur ouvre la console ou le tableau de bord web,
   **Then** un indicateur « masqué » est visible.
2. **Given** le mode masqué, **When** l'utilisateur consulte l'aide ou la version, **Then** il
   peut savoir que le mode est actif.

---

### Edge Cases

- Nom de famille composé ou à particule (« de la Fontaine », « Martin-Dubois ») : une seule
  initiale suivie d'un point (« F. », « M. »).
- Contact sans prénom : nom affiché réduit à son premier mot, puis initiales des mots suivants ;
  contact sans aucun nom : seul l'alias s'affiche.
- Numéro très court (numéro court, 4 à 6 chiffres) : seuls les deux derniers chiffres restent
  lisibles, sans indicatif.
- Numéro saisi par l'utilisateur et renvoyé dans un message d'erreur (numéro invalide, contact
  introuvable) : masqué aussi.
- Deux contacts dont l'affichage masqué est identique (« Marie D. » et « Marie D. ») : l'alias,
  toujours visible, permet de les distinguer.
- Sortie JSON (`--json`) en mode masqué : elle reste complète, et un avertissement sur la
  sortie d'erreur rappelle qu'elle n'est pas masquée.
- Mode masqué activé dans un service lancé en arrière-plan : le service respecte le réglage
  choisi au lancement.
- Adresse Bluetooth du téléphone (`devices`, `check`) : seule la première moitié reste lisible.
- Texte de SMS de plus de 20 caractères : coupé après le 20e caractère (sans couper un emoji ou
  un caractère accentué en deux), suivi de « … ».

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: Le système MUST proposer un mode masqué, désactivé par défaut, activable pour une
  commande par une option globale et pour toute une séance par une variable d'environnement.
- **FR-002**: Le mode masqué MUST ne modifier que l'affichage : les données enregistrées, les
  envois, la file et les règles de sécurité d'envoi MUST rester identiques.
- **FR-003**: En mode masqué, le nom de famille MUST être réduit à son initiale suivie d'un point ;
  le prénom MUST rester lisible.
- **FR-004**: En mode masqué, le nom affiché d'un contact MUST garder son premier mot et réduire
  chaque mot suivant à son initiale suivie d'un point.
- **FR-005**: En mode masqué, un numéro MUST ne laisser lisibles que son indicatif de pays (s'il
  est au format international) et ses deux derniers chiffres ; les autres chiffres MUST être
  remplacés par un caractère de masquage, en gardant une longueur qui ne révèle pas le nombre
  exact de chiffres.
- **FR-006**: En mode masqué, les autres champs personnels d'une fiche (adresse e-mail,
  identifiant client, organisation, fonction, anniversaire, note) MUST être masqués : l'e-mail ne
  laisse lisibles que sa première lettre et l'extension de son domaine, les autres champs sont
  remplacés entièrement par un marqueur de masquage.
- **FR-007**: L'alias d'un contact et le nom d'un groupe MUST rester lisibles, car l'utilisateur
  les tape dans ses commandes.
- **FR-008**: En mode masqué, le texte d'un SMS MUST être réduit à ses 20 premiers caractères
  suivis de « … » ; un texte de 20 caractères ou moins reste entier. Le texte envoyé n'est pas
  modifié.
- **FR-009**: Le masquage MUST s'appliquer à tout l'affichage destiné à un humain : sortie
  texte (standard et d'erreur), console plein écran et pages web.
- **FR-009a**: La sortie JSON (`--json`) et les réponses de l'API locale MUST rester complètes,
  même en mode masqué ; quand une commande produit du JSON en mode masqué, un avertissement sur
  la sortie d'erreur MUST rappeler que le JSON n'est pas masqué.
- **FR-010**: En mode masqué, l'adresse Bluetooth du téléphone MUST ne laisser lisible que sa
  première moitié.
- **FR-011**: La console MUST proposer une touche qui bascule le masquage pendant l'exécution, et
  afficher en permanence un indicateur quand le masquage est actif.
- **FR-012**: En mode masqué, la console MUST NOT ouvrir de formulaire de contact (création,
  modification, suppression) : elle MUST afficher un message invitant à désactiver d'abord le
  masquage avec la touche de bascule.
- **FR-013**: Le tableau de bord web MUST afficher un indicateur quand le masquage est actif.
- **FR-014**: Le principe III (affichage du numéro et du nom retenus avant envoi) MUST être
  respecté sous forme masquée : la confirmation montre le nom et le numéro masqués.
- **FR-015**: Sans mode masqué, tous les affichages MUST rester strictement identiques au
  comportement actuel, y compris la sortie JSON.
- **FR-016**: Les journaux restent régis par le principe II (aucun contact ni texte) ; le mode
  masqué MUST NOT y ajouter d'information.

### Key Entities

- **Mode masqué**: réglage d'affichage actif ou non, choisi au lancement d'une commande ou d'un
  service (option ou variable d'environnement) et, dans la console, basculable en direct.
- **Règle de masquage**: transformation d'une valeur affichée selon son type (prénom, nom de
  famille, nom affiché, numéro, e-mail, autre champ personnel, adresse Bluetooth).

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: En mode masqué, 0 nom de famille complet et 0 numéro complet apparaissent dans
  l'affichage texte des commandes, dans la console et sur les pages web, parcourus avec une base
  de test.
- **SC-002**: L'utilisateur active le masquage pour toute sa séance en une seule action, sans
  rien ajouter à chaque commande.
- **SC-003**: Sans mode masqué, 100 % des sorties existantes (texte et JSON) sont identiques
  avant et après la fonctionnalité.
- **SC-004**: En mode masqué, 100 % des envois partent vers le vrai numéro du destinataire.
- **SC-005**: Dans la console, la bascule du masquage prend effet en moins d'une seconde.
- **SC-006**: Un spectateur reconnaît chaque contact à son prénom et à l'initiale de son nom, et
  peut distinguer deux contacts homonymes grâce à l'alias.

## Assumptions

- Les noms de l'option et de la variable d'environnement suivent les conventions existantes
  (`--json`, `BSMS_DEVICE`) et sont fixés au plan (ex. `--mask`, `BSMS_MASK`).
- Le caractère de masquage est « • » et le marqueur d'un champ entièrement masqué est « ••• ».
- Ce que l'utilisateur tape lui-même dans son terminal (arguments de la commande) reste visible :
  pour une démo, il est conseillé d'utiliser des alias plutôt que des numéros.
- L'alias est supposé choisi par l'utilisateur et non sensible ; s'il contient un nom de
  famille, il reste lisible.
- Le nom du téléphone (ex. « Galaxy S23 ») reste lisible.
- `bsms demo` utilise déjà des données fictives ; le mode masqué y fonctionne aussi, sans y être
  nécessaire.
- Les SMS reçus (feature 013, à venir) seront masqués selon les mêmes règles.
