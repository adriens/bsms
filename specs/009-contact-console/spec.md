# Feature Specification: Console interactive du carnet (`bsms contact console`)

**Feature Branch**: `009-contact-console`

**Created**: 2026-12-31

**Status**: Draft

**Input**: User description: "ajoute un mode tui à bsms contact afin que l'édition puisse se faire très facilement également"

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Parcourir et retrouver un contact (Priority: P1)

L'utilisateur lance `bsms contact console` dans un terminal. Il voit le carnet en plein écran,
avec le même en-tête que `bsms console` (base, compteurs, logo, version, onglets). Il se déplace
au clavier, filtre la liste en tapant un fragment et ouvre le détail d'un contact.

**Why this priority**: sans liste ni recherche, aucune édition n'est possible ; c'est le socle.

**Independent Test**: créer 3 contacts fictifs, ouvrir la console, filtrer sur un fragment de
nom, puis ouvrir le détail d'un contact. La liste filtrée et le détail sont corrects.

**Acceptance Scenarios**:

1. **Given** un carnet de 3 contacts, **When** l'utilisateur ouvre la console, **Then** il voit
   une ligne par contact (alias, nom, numéro, groupes), triée par alias, et le nombre de
   contacts et de groupes dans l'en-tête.
2. **Given** la liste affichée, **When** il tape `/` puis `rasta`, **Then** seuls les contacts
   dont l'alias, le nom, le numéro ou la note contient ce fragment (casse ignorée) restent.
3. **Given** un contact sélectionné, **When** il appuie sur Entrée, **Then** il voit sa fiche
   complète : alias, nom, numéro, note, groupes, dates de création et de modification.
4. **Given** un carnet vide, **When** il ouvre la console, **Then** un message indique comment
   ajouter un premier contact (touche `a`).

---

### User Story 2 - Ajouter et modifier un contact dans un formulaire (Priority: P1)

Depuis la liste ou la fiche, l'utilisateur ajoute un contact ou modifie le contact sélectionné
dans un formulaire : alias, nom, numéro, note. Chaque champ est validé à la saisie, et le numéro
tel qu'il sera enregistré (format international si un indicatif est configuré) est affiché.

**Why this priority**: c'est la demande : rendre l'édition très facile, sans retenir d'options.

**Independent Test**: ajouter un contact par le formulaire, modifier son numéro et son alias,
quitter, puis vérifier avec `bsms contact show` que les valeurs sont enregistrées.

**Acceptance Scenarios**:

1. **Given** la liste, **When** l'utilisateur appuie sur `a`, remplit alias et numéro puis
   valide, **Then** le contact est enregistré, sélectionné dans la liste, et un message confirme
   l'ajout avec le numéro retenu.
2. **Given** un indicatif `+687` configuré, **When** il saisit `000001` comme numéro, **Then** le
   formulaire affiche `→ +687000001` avant l'enregistrement.
3. **Given** un contact sélectionné, **When** il appuie sur `e`, change l'alias et le nom puis
   valide, **Then** le contact est enregistré sous son nouvel alias, sans changer ses groupes ni
   les SMS déjà en file ou dans l'historique.
4. **Given** un formulaire ouvert, **When** un champ est invalide (alias mal formé, alias déjà
   pris par un contact ou un groupe, numéro invalide), **Then** le champ est signalé avec la
   règle à respecter, et l'enregistrement est refusé tant qu'il l'est.
5. **Given** un formulaire modifié, **When** il appuie sur Échap, **Then** rien n'est
   enregistré, après confirmation si des champs ont été changés.
6. **Given** un contact modifié par une autre commande pendant l'édition, **When** il valide,
   **Then** l'enregistrement s'appuie sur l'état actuel de la base ; si le contact n'existe plus,
   un message le dit et rien n'est créé à sa place.

---

### User Story 3 - Supprimer un contact (Priority: P2)

L'utilisateur supprime le contact sélectionné avec Suppr (ou Ctrl-D), comme dans `bsms console`.

**Why this priority**: utile pour garder un carnet propre, mais moins fréquent que l'édition.

**Independent Test**: supprimer un contact membre d'un groupe ; il disparaît du carnet et du
groupe, et les SMS déjà en file qui le visaient restent inchangés.

**Acceptance Scenarios**:

1. **Given** un contact sélectionné, **When** il appuie sur Suppr, **Then** une confirmation
   rappelle l'alias, le numéro et les groupes dont il sera retiré ; « o » supprime, toute autre
   touche annule.
2. **Given** la suppression confirmée, **Then** le contact disparaît de la liste et la sélection
   passe à la ligne voisine.

---

### User Story 4 - Gérer les groupes (Priority: P2)

Un second onglet liste les groupes. L'utilisateur crée, renomme ou supprime un groupe, et
coche ou décoche ses membres dans la liste des contacts.

**Why this priority**: les groupes font partie de `bsms contact` ; les éditer membre par membre
en ligne de commande est fastidieux.

**Independent Test**: créer un groupe, y cocher 2 contacts, en décocher 1, puis vérifier avec
`bsms contact group show`.

**Acceptance Scenarios**:

1. **Given** l'onglet groupes, **When** l'utilisateur appuie sur `a` et saisit un nom valide,
   **Then** le groupe est créé, vide.
2. **Given** un groupe sélectionné, **When** il ouvre ses membres, **Then** il voit tous les
   contacts avec une case cochée pour les membres, filtrables avec `/` ; Espace coche ou décoche,
   et chaque changement est enregistré aussitôt.
3. **Given** un groupe sélectionné, **When** il le renomme ou le supprime (avec confirmation),
   **Then** les contacts membres sont conservés.

---

### Edge Cases

- Hors terminal (sortie redirigée, cron), la commande refuse avec le code 2 et cite les commandes
  `bsms contact add`, `edit`, `rm` et `group` équivalentes.
- `--json` n'a pas de sens pour une console : il est refusé (code 2), comme pour `bsms console`.
- Une base inaccessible ou verrouillée : message clair, code 1, rien n'est modifié.
- Le carnet change pendant que la console est ouverte (autre commande, import) : la liste se met
  à jour sans perdre la sélection ni un formulaire en cours de saisie.
- Terminal trop petit : un message demande d'agrandir la fenêtre au lieu d'un affichage cassé.
- Sans indicatif configuré, un numéro local est accepté tel quel avec le même avertissement que
  `bsms contact add`.
- Champs longs (nom, note) : tronqués dans la liste, complets dans la fiche et le formulaire.
- Saisie non ASCII (accents, emoji) dans le nom ou la note : acceptée et affichée correctement.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: bsms MUST proposer `bsms contact console` (alias `bsms contact tui`), qui ouvre le
  carnet en plein écran dans un terminal.
- **FR-002**: La console MUST reprendre l'en-tête, les onglets, les couleurs et les touches de
  navigation de `bsms console` (flèches, `j`/`k`, `/` filtre, Entrée détail, Échap retour, `?`
  aide, `q` quitter, Suppr ou Ctrl-D supprimer).
- **FR-003**: L'onglet contacts MUST lister alias, nom, numéro et groupes, triés par alias, avec
  un filtre insensible à la casse sur l'alias, le nom, le numéro et la note.
- **FR-004**: L'utilisateur MUST pouvoir ajouter (`a`) et modifier (`e`) un contact dans un
  formulaire à quatre champs (alias, nom, numéro, note), avec Tab et Maj-Tab pour changer de
  champ, Entrée sur le dernier champ ou Ctrl-S pour enregistrer, et Échap pour annuler.
- **FR-005**: Le formulaire MUST appliquer exactement les règles de `bsms contact add` et `edit` :
  format d'alias, unicité partagée avec les groupes, validation et normalisation du numéro avec
  l'indicatif configuré, avertissement sans indicatif. Chaque erreur MUST être affichée à côté
  du champ concerné, en français, avec la règle.
- **FR-006**: Le formulaire MUST afficher le numéro normalisé qui sera enregistré dès que le
  numéro saisi est valide.
- **FR-007**: Annuler un formulaire modifié MUST demander confirmation ; une interruption
  (Ctrl-C, fermeture du terminal) MUST NOT enregistrer de saisie partielle.
- **FR-008**: Supprimer un contact MUST demander confirmation en rappelant son alias, son numéro
  et ses groupes.
- **FR-009**: Un onglet groupes MUST permettre de créer, renommer et supprimer un groupe, et
  d'en cocher ou décocher les membres, avec les mêmes règles que `bsms contact group`.
- **FR-010**: Toute modification MUST être enregistrée immédiatement dans la base, de sorte
  qu'une commande lancée en parallèle la voie aussitôt ; la console MUST refléter les
  modifications faites ailleurs en moins de 2 secondes.
- **FR-011**: Modifier ou supprimer un contact ou un groupe depuis la console MUST NOT modifier
  les SMS déjà en file ou dans l'historique.
- **FR-012**: La console MUST NOT envoyer de SMS ni contacter le téléphone.
- **FR-013**: Hors terminal ou avec `--json`, la commande MUST refuser avec le code 2 et indiquer
  les commandes non interactives équivalentes.
- **FR-014**: La console MUST NOT écrire d'alias, de nom ni de numéro dans un journal ou une
  trace ; `--verbose` est refusé comme pour `bsms console`.
- **FR-015**: L'aide de la commande MUST contenir des exemples avec des données fictives, et le
  README MUST décrire la console et ses touches.
- **FR-016**: Les tests MUST piloter la console sans terminal réel, sur une base temporaire avec
  des contacts fictifs.

### Key Entities

- **Contact** (existant) : alias, nom, numéro normalisé, note, groupes, dates.
- **Groupe** (existant) : nom, description, membres.
- **Formulaire** : copie de travail des champs d'un contact, avec l'erreur de chaque champ et le
  numéro normalisé prévu ; il n'existe que dans la console et n'est jamais enregistré partiellement.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Modifier le numéro d'un contact existant prend moins de 15 secondes et aucune option
  à connaître.
- **SC-002**: Ajouter un contact par le formulaire prend moins de 30 secondes.
- **SC-003**: 100 % des saisies refusées par `bsms contact add` ou `edit` sont aussi refusées par
  le formulaire, avec la même règle.
- **SC-004**: 0 saisie partielle enregistrée après une annulation ou une interruption.
- **SC-005**: Sur un carnet de 1 000 contacts, la liste s'affiche et le filtre répond en moins
  d'une demi-seconde.
- **SC-006**: Une modification faite par une autre commande apparaît dans la console en moins de
  2 secondes.

## Assumptions

- La commande vit sous `bsms contact`, au nom de `bsms console` pour la cohérence, avec l'alias
  `tui`.
- `bsms contact` sans sous-commande continue d'afficher l'aide ; la console s'ouvre seulement
  par sa sous-commande.
- L'import vCard reste en ligne de commande (choix de fichier peu pratique dans une console).
- Le réglage de l'indicatif reste dans `bsms config` ; la console l'affiche dans l'en-tête et
  l'utilise.
- Aucune nouvelle donnée n'est stockée : pas de migration de la base.
- L'envoi d'un SMS depuis la console du carnet est hors périmètre ; il se fait par `bsms send`
  ou `bsms console`.
