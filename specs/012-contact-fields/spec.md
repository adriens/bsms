# Feature Specification: Fiche contact enrichie (identifiant client, e-mail, opt-out…)

**Feature Branch**: `012-contact-fields`

**Created**: 2027-01-01

**Status**: Draft

**Input**: User description: "dans la table des contacts, je voudrais une colonne dédiée au
client_id, par exemple pour aider au suivi via un CRM. prévois aussi un champ pour l'adresse
mail, un displayname et propose d'autres champs classiques pour un contact." Champs retenus :
identifiant client, e-mail, nom affiché, prénom, nom de famille, organisation, fonction,
anniversaire, langue, refus des SMS (opt-out). Choix du nom affiché (A) : le champ « nom »
actuel devient le nom affiché ; s'il est vide, on affiche « Prénom Nom », sinon l'alias.

## Clarifications

### Session 2027-01-01

- Q: Que devient le champ « nom » actuel face au nom affiché ? → A: Il devient le nom affiché ; l'option et la clé JSON actuelles restent acceptées ; s'il est vide, on affiche « Prénom Nom », sinon l'alias.
- Q: Un envoi direct au numéro d'un contact qui refuse les SMS est-il bloqué ? → A: Oui, quel que soit le canal, sauf option explicite pour passer outre.
- Q: Un SMS déjà en file quand le destinataire passe en refus part-il ? → A: Non ; vérifié juste avant l'envoi, il passe à « annulé », sauf s'il a été mis en file en passant outre le refus.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Relier un contact à sa fiche CRM (Priority: P1)

L'utilisateur enregistre, pour chaque contact, l'identifiant du client dans son CRM. Il retrouve
ensuite un contact par cet identifiant, et le voit dans les sorties JSON pour rapprocher les
envois de son CRM dans ses scripts.

**Why this priority**: c'est la demande principale : le suivi des envois côté CRM.

**Independent Test**: ajouter un contact avec un identifiant client, puis le retrouver par cet
identifiant et le lire dans la sortie JSON de la fiche.

**Acceptance Scenarios**:

1. **Given** un carnet sans le client `CRM-0001`, **When** l'utilisateur ajoute un contact avec cet
   identifiant client, **Then** la fiche du contact l'affiche, en texte comme en JSON.
2. **Given** un contact avec l'identifiant `CRM-0001`, **When** l'utilisateur cherche ce client,
   **Then** il obtient ce seul contact.
3. **Given** un contact avec l'identifiant `CRM-0001`, **When** l'utilisateur tente de donner le même
   identifiant à un autre contact, **Then** l'opération est refusée avec un message qui nomme le
   contact qui le porte déjà.
4. **Given** un contact avec un identifiant client, **When** l'utilisateur l'efface, **Then** le
   contact n'a plus d'identifiant et cet identifiant redevient libre.

---

### User Story 2 - Respecter le refus des SMS (Priority: P1)

L'utilisateur marque un contact qui ne veut plus recevoir de SMS. À partir de là, `bsms`
refuse de lui envoyer un SMS, qu'il soit visé par son alias ou via un groupe, et la date du refus
est conservée.

**Why this priority**: envoyer un SMS à quelqu'un qui l'a refusé dérange une vraie personne et
peut poser un problème légal ; c'est le champ le plus important pour la sécurité des envois.

**Independent Test**: marquer un contact comme refusant les SMS, puis tenter un envoi direct et un
envoi à un groupe qui le contient : l'envoi direct est refusé, l'envoi de groupe part vers les
autres membres seulement.

**Acceptance Scenarios**:

1. **Given** un contact marqué comme refusant les SMS, **When** l'utilisateur lui envoie un SMS par
   son alias, **Then** l'envoi est refusé avant toute mise en file, avec un message qui explique
   pourquoi et comment lever le refus.
2. **Given** un groupe de 3 contacts dont un refuse les SMS, **When** l'utilisateur envoie au
   groupe, **Then** seuls les 2 autres reçoivent le SMS, et le contact exclu est signalé dans le
   récapitulatif.
3. **Given** un contact qui refuse les SMS, **When** l'utilisateur affiche sa fiche, **Then** il
   voit le refus et sa date.
4. **Given** un contact qui refuse les SMS, **When** l'utilisateur lève le refus, **Then** les envois
   redeviennent possibles et la date du refus est effacée.
5. **Given** un contact qui refuse les SMS, **When** quelqu'un envoie un SMS directement à son
   numéro, sans passer par l'alias (CLI, fichier ou API), **Then** l'envoi est refusé aussi, car
   le numéro est reconnu comme celui d'un contact qui refuse.
6. **Given** le même contact, **When** l'utilisateur envoie à son numéro ou à son alias en
   demandant explicitement de passer outre le refus, **Then** le SMS est mis en file et part.

---

### User Story 3 - Compléter la fiche d'un contact (Priority: P2)

L'utilisateur renseigne ou modifie, à l'ajout ou plus tard, l'adresse e-mail, le prénom, le nom
de famille, le nom affiché, l'organisation, la fonction, l'anniversaire et la langue préférée
d'un contact. Le nom affiché lors des envois est le nom affiché s'il est renseigné, sinon
« Prénom Nom », sinon l'alias.

**Why this priority**: enrichit le carnet et prépare des usages futurs (modèles par langue, SMS
d'anniversaire), sans changer les envois.

**Independent Test**: ajouter un contact avec tous les champs, l'afficher, en effacer un, et
vérifier le nom affiché dans chaque cas.

**Acceptance Scenarios**:

1. **Given** un contact sans nom affiché, avec le prénom « Jeanne » et le nom « Fictive », **When**
   l'utilisateur lui envoie un SMS, **Then** le récapitulatif affiche « Jeanne Fictive » et le
   numéro.
2. **Given** le même contact avec le nom affiché « Maman », **When** l'utilisateur lui envoie un SMS,
   **Then** le récapitulatif affiche « Maman ».
3. **Given** un contact sans nom affiché, ni prénom, ni nom, **When** il est affiché, **Then** son
   alias est utilisé.
4. **Given** une adresse e-mail, une date ou une langue invalide, **When** l'utilisateur la saisit,
   **Then** elle est refusée avec un exemple de format valide, et rien n'est enregistré.
5. **Given** un contact dont l'anniversaire est connu sans l'année, **When** l'utilisateur saisit le
   jour et le mois seuls, **Then** la date est acceptée.
6. **Given** l'assistant interactif d'ajout de contact, **When** l'utilisateur le suit, **Then** il
   peut renseigner les nouveaux champs ou les passer.

---

### User Story 4 - Conserver ses contacts et scripts existants (Priority: P1)

Après la mise à jour, les contacts existants sont intacts : leur nom actuel devient leur nom
affiché, les nouveaux champs sont vides et personne n'est marqué comme refusant les SMS. Les
scripts qui utilisent l'option ou la clé JSON du nom continuent de fonctionner.

**Why this priority**: une mise à jour ne doit ni perdre ni altérer des données, ni casser
l'existant.

**Independent Test**: ouvrir une base de la version précédente avec des contacts : chaque nom se
retrouve en nom affiché, les anciennes commandes et la sortie JSON fonctionnent comme avant.

**Acceptance Scenarios**:

1. **Given** une base de la version précédente avec un contact nommé « Rastadidi », **When**
   l'utilisateur lance une commande de la nouvelle version, **Then** le contact a le nom affiché
   « Rastadidi », les nouveaux champs vides et aucun refus des SMS.
2. **Given** un script qui ajoute un contact avec l'option du nom actuelle, **When** il est lancé
   avec la nouvelle version, **Then** le nom est enregistré comme nom affiché.
3. **Given** un script qui lit la clé JSON du nom actuelle, **When** il lit une fiche avec la
   nouvelle version, **Then** il y trouve toujours le nom affiché.

---

### User Story 5 - Importer les nouveaux champs depuis un vCard (Priority: P3)

Lors de l'import d'un fichier vCard (export du téléphone), les champs prénom, nom de famille,
e-mail, organisation, fonction et anniversaire sont repris quand ils existent.

**Why this priority**: évite de ressaisir des données déjà présentes dans le téléphone ; l'import
reste utile sans.

**Independent Test**: importer un vCard fictif complet, puis afficher le contact créé : chaque champ
présent dans la fiche vCard est repris.

**Acceptance Scenarios**:

1. **Given** une fiche vCard avec prénom, nom, e-mail, organisation, fonction et anniversaire,
   **When** l'utilisateur l'importe, **Then** le contact créé porte ces valeurs.
2. **Given** une fiche avec plusieurs e-mails, **When** elle est importée, **Then** l'e-mail préféré
   est retenu, sinon le premier.
3. **Given** une fiche dont un champ est invalide (date illisible), **When** elle est importée,
   **Then** ce champ est ignoré avec un avertissement, et le reste du contact est importé.

---

### Edge Cases

- L'identifiant client est comparé tel quel, sensible à la casse (`crm-1` et `CRM-1` sont deux
  clients différents), après retrait des espaces en début et en fin.
- Deux contacts peuvent partager la même adresse e-mail (adresse familiale).
- Un SMS déjà en file pour un numéro qui passe ensuite en refus est vérifié juste avant l'envoi :
  il passe à l'état « annulé » au lieu de partir, et le journal l'indique sans numéro ni texte.
  Un SMS mis en file en passant outre le refus part quand même.
- Un groupe dont tous les membres refusent les SMS : l'envoi est refusé, rien n'est mis en file.
- Le refus des SMS n'est jamais écrit dans les journaux avec le nom ou le numéro du contact.
- Le nom affiché calculé « Prénom Nom » n'a qu'un seul espace quand l'un des deux manque (pas
  d'espace en trop).
- La recherche de contacts par fragment couvre aussi le prénom, le nom de famille, l'organisation
  et l'identifiant client.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: Un contact MUST pouvoir porter, en plus des champs actuels : un identifiant client,
  une adresse e-mail, un prénom, un nom de famille, une organisation, une fonction, une date
  d'anniversaire, une langue préférée et un refus des SMS avec sa date. Tous sont facultatifs ;
  le refus vaut « non » par défaut.
- **FR-002**: L'identifiant client MUST être unique parmi les contacts quand il est renseigné ;
  plusieurs contacts MAY ne pas en avoir.
- **FR-003**: L'utilisateur MUST pouvoir retrouver un contact par son identifiant client exact.
- **FR-004**: Les valeurs MUST être validées à la saisie : e-mail au format adresse valide,
  anniversaire en date complète (année-mois-jour) ou en jour et mois seuls, langue en code de
  langue standard (ex. `fr`, `en`, `fr-NC`), textes sur une ligne et de longueur bornée.
  Une valeur invalide MUST être refusée sans rien enregistrer.
- **FR-005**: Les règles de validité MUST être garanties par la base elle-même, en plus de la
  validation à la saisie, pour qu'aucune valeur invalide ne puisse y être écrite.
- **FR-006**: Le nom affiché lors des envois, dans les listes et les fiches MUST être : le nom
  affiché s'il est renseigné, sinon « Prénom Nom » (ou celui des deux qui est renseigné), sinon
  l'alias.
- **FR-007**: L'ancien champ « nom » MUST devenir le nom affiché ; l'option et la clé JSON
  actuelles du nom MUST rester acceptées et renvoyées, comme équivalents du nom affiché.
- **FR-008**: La mise à jour de la base MUST conserver tous les contacts existants sans en
  modifier les valeurs, et MUST NOT découper automatiquement un nom en prénom et nom.
- **FR-009**: Un envoi par alias à un contact qui refuse les SMS MUST être refusé avant toute mise
  en file, avec un message qui donne la raison et la commande pour lever le refus.
- **FR-009a**: Un envoi direct à un numéro qui est celui d'un contact qui refuse les SMS MUST être
  refusé de la même façon, quel que soit le canal (CLI, fichier, API locale).
- **FR-009b**: L'utilisateur MUST pouvoir passer outre le refus pour un envoi donné, par une option
  explicite ; ce choix MUST être conservé avec le SMS en file.
- **FR-009c**: Juste avant l'envoi, un SMS en file dont le numéro est celui d'un contact qui refuse
  les SMS MUST passer à l'état « annulé » au lieu de partir, sauf s'il a été mis en file en passant
  outre le refus.
- **FR-010**: Un envoi à un groupe MUST exclure les membres qui refusent les SMS et les signaler
  dans le récapitulatif ; si tous les membres sont exclus, l'envoi MUST être refusé.
- **FR-011**: Marquer un refus MUST enregistrer sa date ; lever le refus MUST effacer cette date.
- **FR-012**: Chaque nouveau champ MUST pouvoir être renseigné à l'ajout, modifié et effacé, et
  MUST apparaître dans la fiche du contact, en texte comme en JSON.
- **FR-013**: L'assistant interactif d'ajout de contact MUST proposer les nouveaux champs, chacun
  pouvant être passé.
- **FR-014**: L'import vCard MUST reprendre le prénom, le nom de famille, l'e-mail, l'organisation,
  la fonction et l'anniversaire quand ils existent ; un champ invalide MUST être ignoré avec un
  avertissement, sans bloquer le contact.
- **FR-015**: La recherche par fragment MUST porter aussi sur le prénom, le nom de famille,
  l'organisation et l'identifiant client.
- **FR-016**: Les journaux MUST NOT contenir les nouveaux champs (e-mail, identifiant client, etc.),
  comme pour les autres données de contact.

### Key Entities

- **Contact** : alias, numéro, nom affiché (ex-« nom »), prénom, nom de famille, identifiant client
  (unique s'il est renseigné), e-mail, organisation, fonction, anniversaire (date complète ou jour
  et mois), langue préférée, refus des SMS et date du refus, note, groupes, dates de création et
  de modification.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: 100 % des contacts d'une base de la version précédente sont présents et inchangés
  après la mise à jour, avec leur nom en nom affiché.
- **SC-002**: Aucun SMS n'est mis en file pour un contact qui refuse les SMS, que l'envoi vise son
  alias ou un groupe qui le contient.
- **SC-003**: Un contact est retrouvé par son identifiant client en une seule commande.
- **SC-004**: Aucune valeur invalide (e-mail, date, langue, identifiant en double) ne peut être
  enregistrée, ni par le CLI, ni par l'import, ni par écriture directe dans la base.
- **SC-005**: Les scripts existants qui gèrent des contacts fonctionnent sans modification.

## Assumptions

- Un seul e-mail et un seul numéro par contact pour l'instant ; plusieurs numéros ou e-mails
  feront l'objet d'une fonctionnalité ultérieure.
- L'adresse postale est hors périmètre (non retenue).
- L'identifiant client est un texte libre d'au plus 64 caractères, sans espace en début ni en fin.
- Prénom, nom de famille, organisation et fonction : 100 caractères au plus, sur une ligne.
- La langue préférée est enregistrée, mais ne change rien aux envois pour l'instant.
- Le refus des SMS est géré à la main ; sa pose automatique à la réception d'un « STOP » viendra
  avec la fonctionnalité de réception.
- La page web, le tableau de bord et l'API locale n'exposent pas les contacts aujourd'hui ; cette
  fonctionnalité n'y ajoute rien.
