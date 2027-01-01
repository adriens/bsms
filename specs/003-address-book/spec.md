# Feature Specification: Carnet d'adresses et envoi par alias

**Feature Branch**: `003-address-book`

**Created**: 2026-12-31

**Status**: Draft

**Input**: User description: "implémenter une fonctionnalité de carnet d'adresse afin par exemple de pouvoir envoyer un sms à des alias, et maintenir le carnet dans la base de données"

## User Scenarios & Testing *(mandatory)*

## Clarifications

### Session 2026-12-31

- Q: Quelle source d'import en lot des contacts ? → A: un fichier vCard (`.vcf`) exporté du
  téléphone ; pas d'import Bluetooth (PBAP) dans cette version.
- Q: Groupes de contacts dans cette version ? → A: oui ; un nom de groupe s'utilise comme un
  alias et envoie un SMS par membre.
- Q: Quelle aide à la saisie dans le terminal ? → A: complétion shell (Tab) des alias et
  groupes, et assistant interactif pas à pas pour créer un contact ou un groupe.
- Q: Comment enregistrer un numéro sans indicatif dans le carnet ? → A: un indicatif par défaut
  configurable convertit les numéros locaux au format international à l'enregistrement ; sans
  indicatif configuré, le numéro est gardé tel quel avec un avertissement.
- Q: Où configurer l'indicatif par défaut ? → A: réglage stocké dans la base (commande de
  configuration), identique pour le shell, cron et les services utilisant la même base.
- Q: Faut-il une confirmation avant un envoi à un groupe ? → A: oui, dans un terminal (o/N avec
  la liste des destinataires) ; hors terminal, refus sans `--force` ; `--force` passe sans
  confirmation.

### User Story 1 - Envoyer un SMS à un alias (Priority: P1)

L'utilisateur ne veut plus retaper ni retenir des numéros : il enregistre un contact sous un
alias court (ex. `michele`) et l'utilise partout où bsms attend un numéro, en envoi immédiat
comme en file d'attente. bsms remplace l'alias par le numéro du contact et affiche toujours le
numéro retenu et le nom du contact.

**Why this priority**: c'est la valeur demandée : envoyer à un alias plutôt qu'à un numéro,
depuis le terminal ou un script, sans risque de se tromper de destinataire.

**Independent Test**: enregistrer un contact `michele` avec un numéro fictif, lancer
`send michele "…"` contre un téléphone simulé → le SMS part vers ce numéro, la sortie indique
le nom et le numéro ; `send inconnu "…"` → rien n'est envoyé.

**Acceptance Scenarios**:

1. **Given** un contact d'alias `michele`, **When** l'utilisateur lance `send michele "texte"`,
   **Then** le SMS est envoyé au numéro du contact, et la sortie affiche le nom (ou l'alias) et
   le numéro retenu.
2. **Given** le même contact, **When** l'utilisateur lance `send --queue michele "texte"`,
   **Then** le SMS est mis en file avec le numéro du contact au moment de la mise en file.
3. **Given** aucun contact d'alias `michel`, **When** l'utilisateur lance `send michel "texte"`,
   **Then** rien n'est envoyé ni mis en file, le message d'erreur cite les alias proches
   (ex. `michele`) et indique comment ajouter le contact.
4. **Given** un destinataire écrit comme un numéro (ex. `+687000001`), **When** l'utilisateur
   l'utilise, **Then** bsms le traite comme un numéro, exactement comme avant cette fonctionnalité.
5. **Given** l'alias saisi avec une autre casse (`Michele`), **When** l'utilisateur l'utilise,
   **Then** il désigne le même contact.
6. **Given** `--json`, **When** l'envoi ou la mise en file réussit, **Then** l'objet JSON contient
   l'alias et le nom du contact en plus du numéro.

---

### User Story 2 - Gérer le carnet (Priority: P1)

L'utilisateur ajoute, consulte, modifie et supprime ses contacts depuis la ligne de commande.
Le carnet est conservé dans la base locale de bsms, avec la file d'attente.

**Why this priority**: sans gestion du carnet, aucun alias n'existe ; c'est le préalable de la
story 1.

**Independent Test**: ajouter deux contacts, les lister, renommer l'alias de l'un, changer le
numéro de l'autre, en supprimer un, relister → le carnet reflète chaque opération, sans
Bluetooth.

**Acceptance Scenarios**:

1. **Given** un carnet vide, **When** l'utilisateur ajoute un contact (alias, numéro, nom
   facultatif), **Then** le contact est enregistré et confirmé, avec le numéro normalisé selon
   FR-021 (format international si un indicatif par défaut est configuré).
2. **Given** un alias déjà utilisé (quelle que soit la casse), **When** l'utilisateur ajoute un
   contact avec cet alias, **Then** rien n'est enregistré et le code est 2.
3. **Given** un numéro ou un alias invalide, **When** l'utilisateur ajoute le contact, **Then**
   rien n'est enregistré, le message explique la règle et le code est 2.
4. **Given** des contacts, **When** l'utilisateur liste le carnet, **Then** une ligne par
   contact (alias, nom, numéro) triée par alias, et un objet JSON avec `--json`.
5. **Given** un contact, **When** l'utilisateur modifie son alias, son nom ou son numéro,
   **Then** la modification est enregistrée, avec les mêmes validations qu'à l'ajout.
6. **Given** un contact, **When** l'utilisateur le supprime, **Then** il n'existe plus ; les SMS
   déjà en file ou dans l'historique gardent leur numéro.
7. **Given** une recherche par fragment (alias, nom ou numéro), **When** l'utilisateur la
   lance, **Then** seuls les contacts correspondants sont listés.

---

### User Story 3 - Remplir le carnet sans tout ressaisir (Priority: P2)

L'utilisateur a déjà ses contacts dans son téléphone. Il les exporte en fichier vCard (`.vcf`,
format d'export standard d'Android) et importe ce fichier dans le carnet de bsms, sans saisir
chaque contact à la main. L'import ne passe pas par le Bluetooth.

**Why this priority**: confort important pour un carnet de plus de quelques contacts, mais
l'envoi par alias fonctionne sans.

**Independent Test**: importer un fichier vCard fictif de 4 fiches (une valide, une sans
numéro, une dont l'alias existe déjà, une avec deux numéros) → 2 contacts ajoutés, les 2
autres signalés avec leur cause, aucun contact existant écrasé.

**Acceptance Scenarios**:

1. **Given** un fichier vCard, **When** l'utilisateur l'importe, **Then** chaque fiche valide
   devient un contact, et un résumé indique le nombre d'ajoutés, d'ignorés et la cause de
   chaque fiche ignorée.
2. **Given** une fiche sans alias explicite, **When** elle est importée, **Then** son alias est
   dérivé du nom (minuscules, espaces remplacés par `-`, caractères interdits retirés), et le
   nom complet devient le nom d'affichage.
3. **Given** une fiche avec plusieurs numéros, **When** elle est importée, **Then** le numéro
   mobile est retenu (à défaut, le premier), et le résumé le signale.
4. **Given** une fiche dont l'alias dérivé existe déjà, **When** l'import a lieu, **Then** le
   contact existant n'est pas modifié et la fiche est ignorée, sauf option explicite de
   remplacement.
5. **Given** une fiche sans numéro valide, **When** l'import a lieu, **Then** elle est ignorée
   avec la cause.
6. **Given** l'option d'essai à blanc, **When** l'utilisateur importe, **Then** bsms affiche ce
   qui serait ajouté sans rien enregistrer.
7. **Given** un fichier illisible ou qui n'est pas un vCard, **When** l'utilisateur l'importe,
   **Then** rien n'est enregistré et le message l'explique.

---

### User Story 4 - Envoyer à un groupe (Priority: P2)

L'utilisateur crée des groupes nommés de contacts (ex. `famille`, `astreinte`) et envoie le
même SMS à tous les membres d'un coup, par exemple pour une alerte de sécurité. Un nom de
groupe s'utilise comme un alias.

**Why this priority**: utile pour les alertes à plusieurs personnes ; il s'appuie sur le carnet
(stories 1 et 2) et multiplie les envois, d'où des garde-fous.

**Independent Test**: un groupe de 3 contacts, `send --queue famille "…"` → 3 SMS en file, un
par numéro, avec la même priorité et la même échéance ; la sortie liste les 3 destinataires.

**Acceptance Scenarios**:

1. **Given** des contacts, **When** l'utilisateur crée un groupe, y ajoute ou en retire des
   membres, le renomme ou le supprime, **Then** chaque opération est enregistrée ; supprimer un
   groupe ne supprime pas ses contacts.
2. **Given** un groupe, **When** l'utilisateur lui envoie un SMS en file, **Then** un SMS par
   membre est mis en file (même texte, priorité et échéance), et la sortie liste chaque
   destinataire (nom et numéro) avec l'identifiant de son SMS.
3. **Given** un groupe, **When** l'utilisateur lui envoie un SMS immédiat, **Then** les SMS sont
   poussés un par un dans une seule session, et la sortie donne le résultat de chaque
   destinataire ; le code de sortie est le plus grave des résultats (3 si un résultat est
   inconnu, sinon 1 si un SMS est rejeté, sinon 0).
4. **Given** un résultat inconnu pendant l'envoi immédiat à un groupe, **When** il survient,
   **Then** l'envoi s'arrête : les membres restants sont listés comme « non envoyés », sans
   tentative.
5. **Given** deux membres avec le même numéro, **When** l'envoi a lieu, **Then** ce numéro ne
   reçoit qu'un SMS.
6. **Given** un groupe vide, **When** l'utilisateur lui envoie un SMS, **Then** rien n'est
   envoyé et le code est 2.
7. **Given** un contact supprimé, **When** il était membre de groupes, **Then** il en est retiré.
8. **Given** `--dry-run`, **When** l'utilisateur envoie à un groupe, **Then** bsms liste les
   destinataires retenus sans rien envoyer ni mettre en file.
9. **Given** un envoi (immédiat ou en file) à un groupe depuis un terminal, **When**
   l'utilisateur le lance sans `--force`, **Then** bsms affiche la liste des destinataires et
   demande une confirmation (o/N) ; toute réponse autre que « o » annule sans rien envoyer ni
   mettre en file (code 1).
10. **Given** un envoi à un groupe hors terminal (script, cron, pipe), **When** `--force` est
    absent, **Then** rien n'est envoyé ni mis en file, le message indique `--force`, et le code
    est 2.
11. **Given** `--force`, **When** l'utilisateur envoie à un groupe, **Then** aucune confirmation
    n'est demandée ; la liste des destinataires est toujours affichée.

---

### User Story 5 - Aide à la saisie dans le terminal (Priority: P3)

L'utilisateur ne se souvient pas toujours des alias exacts et veut créer un contact ou un
groupe sans connaître toutes les options. bsms complète les alias et noms de groupe avec la
touche Tab, et propose un assistant interactif qui pose les questions une par une.

**Why this priority**: confort d'usage ; tout reste faisable avec les commandes et options
des stories 1, 2 et 4.

**Independent Test**: demander les complétions pour `send mi` sur un carnet fictif → `michele`
proposé ; lancer l'assistant d'ajout avec des réponses simulées → le contact est créé avec les
mêmes validations qu'en ligne de commande.

**Acceptance Scenarios**:

1. **Given** le script de complétion installé (bash, zsh ou fish), **When** l'utilisateur tape
   Tab sur le destinataire de `send` ou l'argument d'une commande de contact ou de groupe,
   **Then** les alias et noms de groupe commençant par la saisie sont proposés, avec le nom
   d'affichage en description quand le shell le permet.
2. **Given** une base illisible, **When** la complétion est demandée, **Then** aucune
   proposition et aucun message d'erreur ne perturbent le terminal.
3. **Given** l'assistant d'ajout de contact, **When** l'utilisateur répond aux questions (alias,
   numéro, nom, groupes), **Then** chaque réponse est validée immédiatement, une réponse
   invalide est redemandée avec la règle, et un récapitulatif est confirmé avant
   l'enregistrement.
4. **Given** l'assistant de création de groupe, **When** l'utilisateur choisit les membres
   parmi les contacts, **Then** le groupe est créé après confirmation du récapitulatif.
5. **Given** une entrée qui n'est pas un terminal (script, pipe), **When** l'assistant est
   demandé, **Then** il refuse avec le code 2 et indique les options non interactives
   équivalentes.
6. **Given** l'assistant, **When** l'utilisateur l'interrompt (Ctrl+C ou Ctrl+D), **Then** rien
   n'est enregistré.
7. **Given** l'aide (`--help`) des commandes de contact et de groupe, **When** l'utilisateur la
   lit, **Then** elle contient des exemples avec des données fictives.

---

### Edge Cases

- Alias qui ressemble à un numéro (`0612`, `+33…`) : refusé à l'ajout, pour qu'un destinataire
  soit toujours sans ambiguïté un numéro ou un alias.
- Alias qui correspond à une commande ou une option (`--queue`, `-`) : refusé.
- Deux contacts avec le même numéro sous des alias différents : permis ; l'affichage indique
  l'alias utilisé. *Remplacé par 026 : un numéro (et un e-mail) n'appartient qu'à un contact.*
- Contact supprimé ou modifié alors qu'un SMS vers lui est en file : le SMS part au numéro
  enregistré lors de la mise en file.
- Carnet vide et alias saisi : erreur « contact introuvable » avec la commande d'ajout.
- Base du carnet illisible ou verrouillée : envoi par alias refusé avec un message clair ;
  l'envoi à un numéro littéral reste possible.
- Alias avec accents ou majuscules : comparaison insensible à la casse ; les accents sont
  gardés tels quels.
- Lecture depuis un pipe (`echo texte | bsms send michele`) : l'alias est résolu de la même
  façon.
- Contact modifié ou supprimé pendant que l'assistant de groupe est ouvert : la validation
  finale refuse les membres disparus et l'indique.
- Indicatif par défaut configuré après coup : les contacts déjà enregistrés avec un numéro local
  ne sont pas convertis automatiquement ; les modifier ou les réimporter les convertit.
- Fiche vCard au numéro écrit `+687 74.18.06` ou `(687) 741806` : espaces et ponctuation sont
  retirés avant la conversion.
- Nom de groupe renommé alors que des SMS envoyés à ce groupe sont en file : ces SMS gardent
  l'ancien nom à l'affichage.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: bsms MUST conserver un carnet de contacts local, durable, dans la même base que la
  file d'attente, avec les mêmes protections (lisible par l'utilisateur seul).
- **FR-002**: Un contact MUST avoir un alias unique (insensible à la casse) et un numéro valide
  selon les règles de `send` ; il PEUT avoir un nom d'affichage et une note.
- **FR-003**: Un alias MUST commencer par une lettre et ne contenir que des lettres, chiffres,
  `-`, `_` et `.` (1 à 32 caractères) ; tout autre alias est refusé avec la règle (code 2).
- **FR-004**: Partout où bsms accepte un numéro de destinataire (`send`, `send --queue`), il MUST
  accepter un alias. Un destinataire commençant par `+`, un chiffre ou `(` est un numéro ;
  sinon c'est un alias.
- **FR-005**: Un alias inconnu MUST empêcher tout envoi et toute mise en file ; le message cite
  jusqu'à 3 alias proches et la commande d'ajout ; le code est 2.
- **FR-006**: Avant un envoi ou une mise en file par alias, bsms MUST afficher le numéro retenu
  et le nom du contact (ou l'alias à défaut) ; `--json` MUST inclure `alias`, `name` et
  `number`.
- **FR-007**: Une mise en file par alias MUST figer le numéro au moment de la mise en file, et
  garder l'alias pour l'affichage de la file, de l'historique et de la DLQ.
- **FR-008**: L'utilisateur MUST pouvoir ajouter, lister, rechercher, afficher, modifier et
  supprimer un contact ; chaque commande suit les conventions de bsms (`--json`, messages en
  français, codes 0/1/2).
- **FR-009**: Supprimer ou modifier un contact MUST NOT modifier les SMS déjà en file ou dans
  l'historique.
- **FR-010**: Les journaux (dont ceux du traitement continu de la file) MUST NOT contenir
  d'alias, de nom ni de numéro de contact ; seuls les identifiants de SMS y figurent.
- **FR-011**: Le carnet MUST être ajouté à la base par une migration versionnée, sans perte des
  SMS existants.
- **FR-012**: L'utilisateur MUST pouvoir importer des contacts depuis un fichier vCard, avec
  résumé et essai à blanc, sans jamais écraser un contact existant sans option explicite, et
  sans accès Bluetooth (voir story 3).
- **FR-013**: Les tests MUST utiliser uniquement des numéros et noms fictifs, et ne jamais
  toucher au vrai carnet de l'utilisateur.
- **FR-014**: L'utilisateur MUST pouvoir créer, lister, afficher, renommer et supprimer un
  groupe, et y ajouter ou en retirer des contacts. Un nom de groupe suit les règles d'un alias
  et partage le même espace de noms : un nom ne peut pas être à la fois un contact et un groupe.
  Un groupe ne contient que des contacts, pas d'autres groupes.
- **FR-015**: Un envoi à un groupe MUST créer un SMS par numéro distinct de ses membres, avec le
  même texte, la même priorité et la même échéance, et lister chaque destinataire (nom et
  numéro) ; un groupe vide est refusé (code 2).
- **FR-016**: L'envoi immédiat à un groupe MUST utiliser une seule session, s'arrêter au premier
  résultat inconnu (membres restants « non envoyés ») et renvoyer le code le plus grave (3, puis
  1, puis 0) ; `--json` MUST donner le résultat par destinataire.
- **FR-020**: Tout envoi à un groupe (immédiat ou en file) MUST être confirmé : dans un terminal,
  par « o » après affichage des destinataires (sinon annulation, code 1) ; hors terminal, il est
  refusé (code 2) sauf avec `--force`, qui supprime la confirmation. `--dry-run` ne demande
  rien. L'envoi à un contact seul ne demande pas de confirmation.
- **FR-017**: bsms MUST proposer la complétion shell (bash, zsh, fish) des alias et noms de
  groupe pour le destinataire de `send` et les arguments des commandes de contact et de groupe ;
  une erreur de base MUST rendre une complétion vide, sans message.
- **FR-018**: bsms MUST proposer un assistant interactif pour créer un contact et un groupe :
  questions une par une, validation immédiate de chaque réponse, récapitulatif confirmé avant
  l'enregistrement, rien d'enregistré en cas d'interruption ; hors terminal, il refuse (code 2)
  en indiquant les options équivalentes.
- **FR-019**: L'aide des commandes de contact et de groupe MUST contenir des exemples avec des
  données fictives.
- **FR-021**: L'utilisateur MUST pouvoir configurer un indicatif par défaut (ex. `+687`), stocké
  dans la base de bsms et réglé par une commande de configuration (afficher, définir, effacer),
  pour qu'il s'applique quel que soit le mode de lancement (shell, cron, service). Un indicatif
  invalide (pas `+` suivi de 1 à 3 chiffres) est refusé (code 2). À
  l'ajout, la modification et l'import d'un contact, un numéro local (sans `+`) MUST être
  converti au format international avec cet indicatif, en retirant un éventuel `0` initial de
  préfixe national (ex. `+33` et `0612345678` → `+33612345678`). Sans indicatif configuré, le
  numéro local est gardé tel quel et un avertissement indique comment configurer l'indicatif.
  Les doublons (groupes, import) MUST être détectés sur le numéro ainsi normalisé : un groupe
  n'envoie qu'un SMS par numéro ; une fiche importée dont le numéro appartient déjà à un contact
  est ignorée (« numéro déjà présent : alias »), sauf `--replace` si l'alias est le même. Un numéro
  littéral passé à `send` reste traité comme aujourd'hui, sans conversion.

### Key Entities

- **Contact** : alias (unique, insensible à la casse), nom d'affichage facultatif, numéro
  normalisé (FR-021), note facultative, dates de création et de modification.
- **Réglage** : paire nom/valeur stockée dans la base (ex. `country` = `+687`).
- **SMS en file** (existant) : gagne l'alias du contact utilisé à la mise en file, en plus du
  numéro figé, et le nom du groupe quand il a été envoyé à un groupe.
- **Groupe** : nom (même règles et même espace de noms que les alias), description facultative,
  membres (contacts) ; un contact peut appartenir à plusieurs groupes.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Envoyer à un contact enregistré ne demande que son alias : 0 numéro à saisir.
- **SC-002**: 100 % des envois avec un alias inconnu ou invalide sont refusés sans aucun
  transfert vers le téléphone.
- **SC-003**: 100 % des envois et mises en file par alias affichent le numéro retenu avant ou au
  moment de l'envoi.
- **SC-004**: La recherche d'un contact dans un carnet de 1 000 contacts répond en moins d'une
  seconde.
- **SC-005**: Après la migration, 100 % des SMS en file et de l'historique existants sont
  conservés.
- **SC-006**: 0 alias, nom ou numéro de contact dans les journaux du traitement continu.
- **SC-007**: Un envoi à un groupe de N membres de numéros distincts crée exactement N SMS,
  jamais de doublon.
- **SC-008**: Un contact peut être créé avec l'assistant sans connaître aucune option, en moins
  d'une minute.
- **SC-009**: La complétion propose les alias correspondants en moins d'une demi-seconde sur un
  carnet de 1 000 contacts.

## Assumptions

- Un contact a un seul numéro ; pour plusieurs numéros, l'utilisateur crée plusieurs alias
  (ex. `michele`, `michele-pro`).
- Pas de recherche floue à l'envoi : seul un alias exact (casse ignorée) est résolu ; les alias
  proches ne servent qu'à la suggestion dans le message d'erreur.
- Le carnet est commun à toutes les files ; il vit dans la base désignée par `BSMS_DB`.
- Pas de synchronisation automatique ni bidirectionnelle avec le téléphone dans cette version ;
  pas d'import Bluetooth (PBAP) ni d'export du carnet.
- Pas de limite de taille de groupe ; la confirmation avec la liste des destinataires sert de
  contrôle.
- La complétion s'appuie sur le mécanisme de complétion déjà fourni par le CLI ; l'utilisateur
  installe le script de son shell une fois.
- Le numéro affiché à l'utilisateur dans le résultat d'une commande reste permis (constitution
  II) ; seule la journalisation en est privée.
- L'envoi immédiat par numéro littéral reste identique au comportement actuel.
