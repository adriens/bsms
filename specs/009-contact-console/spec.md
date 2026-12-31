# Feature Specification: Carnet et groupes dans la console (`bsms console`, `bsms contact console`)

**Feature Branch**: `009-contact-console`

**Created**: 2026-12-31

**Updated**: 2027-01-01 (alignement sur la fiche contact enrichie de 012)

**Status**: Draft

**Input**: User description: "ajoute un mode tui à bsms contact afin que l'édition puisse se faire très facilement également" ; puis "je vois pas la partie édition du carnet de contact avec un tui"

## Clarifications

### Session 2027-01-01

- Q: L'édition des contacts vit-elle dans une console à part ou dans des onglets de `bsms console` ? → A: Des onglets Contacts et Groupes dans `bsms console` (à côté de File, Historique, DLQ) ; `bsms contact console` (alias `tui`) ouvre la même console directement sur l'onglet Contacts.
- Q: Peut-on rédiger un SMS vers le contact ou le groupe sélectionné depuis ces onglets ? → A: Non, hors périmètre : les onglets Contacts et Groupes n'envoient rien et ne mettent rien en file ; l'envoi passe par `bsms send` (une rédaction depuis la console pourra faire l'objet d'une fonctionnalité ultérieure).
- Q: L'onglet Contacts permet-il des actions groupées (sélection multiple) ? → A: Non : les actions portent sur un seul contact à la fois ; le seul traitement par lot est l'appartenance à un groupe, par cases à cocher dans l'onglet Groupes.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Parcourir et retrouver un contact (Priority: P1)

L'utilisateur lance `bsms contact console` (ou ouvre l'onglet Contacts de `bsms console`) dans
un terminal. Il voit le carnet en plein écran, dans la même console que la file d'envoi (même
en-tête, mêmes onglets). Il se déplace au clavier, filtre la liste en tapant un fragment et ouvre
la fiche complète d'un contact.

**Why this priority**: sans liste ni recherche, aucune édition n'est possible ; c'est le socle.

**Independent Test**: créer 3 contacts fictifs (dont un avec identifiant client CRM-0001 et un
qui refuse les SMS), ouvrir la console, filtrer sur `CRM-0001`, puis ouvrir la fiche. La liste
filtrée et la fiche sont correctes.

**Acceptance Scenarios**:

1. **Given** un carnet de 3 contacts, **When** l'utilisateur ouvre la console, **Then** il voit
   une ligne par contact (nom affiché, alias, numéro, identifiant client, groupes, marque de
   refus des SMS), triée comme `bsms contact list`, et le nombre de contacts et de groupes dans
   l'en-tête.
2. **Given** la liste affichée, **When** il tape `/` puis un fragment, **Then** seuls les contacts
   retenus par `bsms contact list <fragment>` restent (mêmes champs, casse ignorée).
3. **Given** un contact sélectionné, **When** il appuie sur Entrée, **Then** il voit sa fiche
   complète : alias, nom affiché, prénom, nom, numéro, identifiant client, e-mail, organisation,
   fonction, anniversaire, langue, refus des SMS (avec sa date), note, groupes, dates de création
   et de modification ; les champs vides ne sont pas affichés.
4. **Given** un carnet vide, **When** il ouvre la console, **Then** un message indique comment
   ajouter un premier contact (touche `a`) ou importer un fichier vCard (`bsms contact import`).

---

### User Story 2 - Ajouter et modifier un contact dans un formulaire (Priority: P1)

Depuis la liste ou la fiche, l'utilisateur ajoute un contact ou modifie le contact sélectionné
dans un formulaire qui reprend tous les champs de la fiche. Les champs essentiels (alias, numéro,
prénom, nom, nom affiché, e-mail, identifiant client) viennent en premier ; les autres
(organisation, fonction, anniversaire, langue, refus des SMS, note) suivent dans une section
« Autres champs ». Chaque champ est validé à la saisie, et le numéro tel qu'il sera enregistré
est affiché.

**Why this priority**: c'est la demande : rendre l'édition très facile, sans retenir d'options.

**Independent Test**: ajouter un contact par le formulaire, modifier son numéro, son e-mail et
son identifiant client, quitter, puis vérifier avec `bsms contact show` que les valeurs sont
enregistrées.

**Acceptance Scenarios**:

1. **Given** la liste, **When** l'utilisateur appuie sur `a`, remplit alias et numéro puis
   valide, **Then** le contact est enregistré, sélectionné dans la liste, et un message confirme
   l'ajout avec le numéro retenu.
2. **Given** un indicatif `+687` configuré, **When** il saisit `000001` comme numéro, **Then** le
   formulaire affiche `→ +687000001` avant l'enregistrement.
3. **Given** prénom `Jeanne` et nom `Fictive` saisis et le nom affiché laissé vide, **Then** le
   formulaire montre le nom affiché calculé (`Jeanne Fictive`) comme le fait `bsms contact add`.
4. **Given** un contact sélectionné, **When** il appuie sur `e`, change l'alias, l'e-mail et
   l'organisation puis valide, **Then** le contact est enregistré sous son nouvel alias, sans
   changer ses groupes ni les SMS déjà en file ou dans l'historique.
5. **Given** un formulaire ouvert, **When** un champ est invalide (alias mal formé ou déjà pris
   par un contact ou un groupe, numéro invalide, e-mail invalide, identifiant client déjà
   utilisé, anniversaire illisible, langue invalide, champ trop long), **Then** le champ est
   signalé avec la règle à respecter, et l'enregistrement est refusé tant qu'il l'est.
6. **Given** un champ effacé dans le formulaire d'édition, **When** il valide, **Then** ce champ
   est vidé, comme `bsms contact edit --champ ""`.
7. **Given** un formulaire modifié, **When** il appuie sur Échap, **Then** rien n'est
   enregistré, après confirmation si des champs ont été changés.
8. **Given** un contact modifié par une autre commande pendant l'édition, **When** il valide,
   **Then** seuls les champs changés dans le formulaire sont écrits, sur l'état actuel de la
   base ; si le contact n'existe plus, un message le dit et rien n'est créé à sa place.

---

### User Story 3 - Gérer le refus des SMS d'un contact (Priority: P2)

Depuis la liste ou la fiche, l'utilisateur marque qu'un contact refuse les SMS, ou lève ce
refus, avec une touche dédiée et une confirmation.

**Why this priority**: c'est une action fréquente et sensible (conformité) ; elle doit être
rapide et sans ambiguïté, mais l'édition générale passe d'abord.

**Independent Test**: marquer un contact en refus depuis la console, vérifier avec
`bsms contact show` le refus et sa date, puis le lever.

**Acceptance Scenarios**:

1. **Given** un contact sans refus sélectionné, **When** l'utilisateur appuie sur la touche de
   refus, **Then** une confirmation rappelle le nom et le numéro et précise que les SMS en
   attente vers ce numéro seront annulés au prochain envoi ; après confirmation, la marque de
   refus et sa date apparaissent.
2. **Given** un contact en refus, **When** il appuie sur la même touche et confirme, **Then** le
   refus est levé.

---

### User Story 4 - Supprimer un contact (Priority: P2)

L'utilisateur supprime le contact sélectionné avec Suppr (ou Ctrl-D), comme dans `bsms console`.

**Why this priority**: utile pour garder un carnet propre, mais moins fréquent que l'édition.

**Independent Test**: supprimer un contact membre d'un groupe ; il disparaît du carnet et du
groupe, et les SMS déjà en file qui le visaient restent inchangés.

**Acceptance Scenarios**:

1. **Given** un contact sélectionné, **When** il appuie sur Suppr, **Then** une confirmation
   rappelle le nom affiché, l'alias, le numéro, l'identifiant client et les groupes dont il sera
   retiré ; « o » supprime, toute autre touche annule.
2. **Given** la suppression confirmée, **Then** le contact disparaît de la liste et la sélection
   passe à la ligne voisine.

---

### User Story 5 - Gérer les groupes (Priority: P3)

Un onglet Groupes liste les groupes. L'utilisateur crée, renomme ou supprime un groupe, et
coche ou décoche ses membres dans la liste des contacts.

**Why this priority**: les groupes se gèrent déjà avec `bsms group` ; les éditer membre par
membre en ligne de commande est toutefois fastidieux.

**Independent Test**: créer un groupe, y cocher 2 contacts, en décocher 1, puis vérifier avec
`bsms group show`.

**Acceptance Scenarios**:

1. **Given** l'onglet groupes, **When** l'utilisateur appuie sur `a` et saisit un nom valide
   (et, s'il le souhaite, une description), **Then** le groupe est créé, vide.
2. **Given** un groupe sélectionné, **When** il ouvre ses membres, **Then** il voit tous les
   contacts avec une case cochée pour les membres, filtrables avec `/` ; Espace coche ou décoche,
   et chaque changement est enregistré aussitôt.
3. **Given** un groupe sélectionné, **When** il le renomme ou le supprime (avec confirmation),
   **Then** les contacts membres sont conservés.

---

### Edge Cases

- Hors terminal (sortie redirigée, cron), la commande refuse avec le code 2 et cite les commandes
  `bsms contact add`, `edit`, `rm` et `bsms group` équivalentes.
- `--json` n'a pas de sens pour une console : il est refusé (code 2), comme pour `bsms console`.
- Une base inaccessible ou verrouillée : message clair, code 1, rien n'est modifié.
- Le carnet change pendant que la console est ouverte (autre commande, import, API) : la liste se
  met à jour sans perdre la sélection ni un formulaire en cours de saisie.
- Terminal trop petit : un message demande d'agrandir la fenêtre au lieu d'un affichage cassé ;
  un formulaire plus haut que l'écran défile pour garder le champ actif visible.
- Sans indicatif configuré, un numéro local est accepté tel quel avec le même avertissement que
  `bsms contact add`.
- Identifiant client : la casse compte (`CRM-0001` et `crm-0001` sont distincts), comme en ligne
  de commande.
- Anniversaire sans année (`--12-31`) : accepté et affiché tel quel.
- Champs longs (nom, note) : tronqués dans la liste, complets dans la fiche et le formulaire.
- Saisie non ASCII (accents, emoji) : acceptée et affichée correctement ; les caractères de
  contrôle sont refusés comme en ligne de commande.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: `bsms console` MUST proposer deux onglets supplémentaires, Contacts et Groupes, à
  côté des onglets existants (file, historique, DLQ), accessibles par les mêmes moyens de
  navigation entre onglets. `bsms contact console` (alias `bsms contact tui`) MUST ouvrir cette
  même console directement sur l'onglet Contacts.
- **FR-002**: Les onglets Contacts et Groupes MUST reprendre l'en-tête, les couleurs et les
  touches de navigation de `bsms console` (flèches, `j`/`k`, `/` filtre, Entrée détail, Échap
  retour, `?` aide, `q` quitter, Suppr ou Ctrl-D supprimer) ; l'aide `?` MUST décrire les touches
  de l'onglet courant.
- **FR-003**: L'onglet contacts MUST lister nom affiché, alias, numéro, identifiant client,
  groupes et une marque de refus des SMS, dans l'ordre de `bsms contact list`, avec le même
  filtre par fragment que `bsms contact list`.
- **FR-004**: La fiche MUST afficher tous les champs renseignés du contact, y compris la date du
  refus des SMS et les dates de création et de modification.
- **FR-005**: L'utilisateur MUST pouvoir ajouter (`a`) et modifier (`e`) un contact dans un
  formulaire couvrant tous les champs modifiables par `bsms contact add` et `edit` (alias,
  numéro, prénom, nom, nom affiché, e-mail, identifiant client, organisation, fonction,
  anniversaire, langue, refus des SMS, note), avec les champs essentiels en premier, Tab et
  Maj-Tab pour changer de champ, Ctrl-S pour enregistrer et Échap pour annuler.
- **FR-006**: Le formulaire MUST appliquer exactement les règles de `bsms contact add` et `edit`
  (formats, longueurs, unicité de l'alias partagée avec les groupes, unicité de l'identifiant
  client, normalisation du numéro et de l'anniversaire, avertissement sans indicatif). Chaque
  erreur MUST être affichée à côté du champ concerné, en français, avec la règle.
- **FR-007**: Le formulaire MUST afficher le numéro normalisé qui sera enregistré dès que le
  numéro saisi est valide, et le nom affiché calculé quand ce champ est vide.
- **FR-008**: En édition, seuls les champs modifiés dans le formulaire MUST être écrits ; un champ
  vidé MUST être effacé.
- **FR-009**: Annuler un formulaire modifié MUST demander confirmation ; une interruption
  (Ctrl-C, fermeture du terminal) MUST NOT enregistrer de saisie partielle.
- **FR-010**: Une touche dédiée MUST marquer ou lever le refus des SMS du contact sélectionné,
  après confirmation, avec le même effet que `bsms contact edit --sms-opt-out`.
- **FR-011**: Supprimer un contact MUST demander confirmation en rappelant son nom affiché, son
  alias, son numéro, son identifiant client et ses groupes.
- **FR-011a**: Les actions de l'onglet Contacts (modifier, refuser les SMS, supprimer) MUST porter
  sur le seul contact sélectionné ; il n'y a pas de sélection multiple.
- **FR-012**: Un onglet groupes MUST permettre de créer, renommer et supprimer un groupe, et
  d'en cocher ou décocher les membres, avec les mêmes règles que `bsms group`.
- **FR-013**: Toute modification MUST être enregistrée immédiatement dans la base, de sorte
  qu'une commande lancée en parallèle la voie aussitôt ; la console MUST refléter les
  modifications faites ailleurs en moins de 2 secondes.
- **FR-014**: Modifier ou supprimer un contact ou un groupe depuis la console MUST NOT modifier
  les SMS déjà en file ou dans l'historique (hors annulation des SMS en attente vers un numéro
  en refus, déjà assurée par le prochain envoi).
- **FR-015**: Les onglets Contacts et Groupes MUST NOT envoyer de SMS, en mettre en file, ni contacter le téléphone ;
  le comportement des onglets de file d'envoi reste inchangé.
- **FR-016**: Hors terminal ou avec `--json`, la commande MUST refuser avec le code 2 et indiquer
  les commandes non interactives équivalentes.
- **FR-017**: La console MUST NOT écrire de nom, de numéro, d'e-mail ni d'identifiant client dans
  un journal ou une trace ; `--verbose` est refusé comme pour `bsms console`.
- **FR-018**: L'aide de la commande MUST contenir des exemples avec des données fictives, et le
  README MUST décrire la console et ses touches.
- **FR-019**: Les tests MUST piloter la console sans terminal réel, sur une base temporaire avec
  des contacts fictifs.

### Key Entities

- **Contact** (existant, 012) : alias, nom affiché, prénom, nom, numéro normalisé, identifiant
  client, e-mail, organisation, fonction, anniversaire, langue, refus des SMS et sa date, note,
  groupes, dates.
- **Groupe** (existant) : nom, description, membres.
- **Formulaire** : copie de travail des champs d'un contact, avec l'erreur de chaque champ, le
  numéro normalisé et le nom affiché prévus, et la liste des champs modifiés ; il n'existe que
  dans la console et n'est jamais enregistré partiellement.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Modifier le numéro ou l'e-mail d'un contact existant prend moins de 15 secondes et
  aucune option à connaître.
- **SC-002**: Ajouter un contact (alias, numéro, prénom, nom) par le formulaire prend moins de
  30 secondes.
- **SC-003**: 100 % des saisies refusées par `bsms contact add` ou `edit` sont aussi refusées par
  le formulaire, avec la même règle.
- **SC-004**: 0 saisie partielle enregistrée après une annulation ou une interruption.
- **SC-005**: Sur un carnet de 1 000 contacts, la liste s'affiche et le filtre répond en moins
  d'une demi-seconde.
- **SC-006**: Une modification faite par une autre commande apparaît dans la console en moins de
  2 secondes.

## Assumptions

- Une seule console : `bsms contact console` est un raccourci vers `bsms console` ouvert sur
  l'onglet Contacts, pas une seconde application.
- `bsms contact` sans sous-commande continue d'afficher l'aide ; la console s'ouvre seulement
  par sa sous-commande.
- L'import vCard reste en ligne de commande (choix de fichier peu pratique dans une console).
- Le réglage de l'indicatif reste dans `bsms config` ; la console l'affiche dans l'en-tête et
  l'utilise.
- Aucune nouvelle donnée n'est stockée : pas de migration de la base (les champs viennent de 012).
- Rédiger ou mettre en file un SMS depuis les onglets Contacts et Groupes est hors périmètre ;
  l'envoi se fait par `bsms send`.
- Le choix exact des touches (refus des SMS, ouverture des membres) est fixé au plan, en évitant
  les conflits avec les touches de `bsms console` et la confirmation « o ».
