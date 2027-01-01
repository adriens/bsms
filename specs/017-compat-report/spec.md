# Feature Specification: `bsms compat`, un retour de compatibilité pré-rempli

**Feature Branch**: `017-compat-report`

**Created**: 2027-01-01

**Status**: Draft

**Input**: User description: issue #43, « Commande bsms compat : avis de compatibilité
pré-rempli ». Pour compléter [COMPATIBILITE.md](../../COMPATIBILITE.md) (milestone
« Compatibilité téléphones »), un testeur doit aujourd'hui tout recopier à la main dans le
formulaire « Retour de compatibilité » : versions, résultat de `bsms devices` et de
`bsms check`, etc. `bsms compat` lance les vérifications sans rien envoyer, rassemble
automatiquement ce que la machine et le téléphone exposent déjà, demande seulement ce qui ne
peut pas être deviné (modèle exact, version d'Android), puis affiche un rapport sans donnée
personnelle et un lien qui ouvre l'issue pré-remplie. Rien ne quitte la machine sans action de
l'utilisateur. Précision de l'issue : le nom Bluetooth du téléphone est souvent le nom
commercial (ex. « Galaxy S23 ») ; il peut être **proposé** comme modèle présumé, à confirmer ou
corriger, mais n'est jamais publié sans validation (il peut contenir un prénom).

## Clarifications

### Session 2027-01-01

- Q: `bsms compat` propose-t-il un envoi de test au propre numéro de l'utilisateur ? → A: Non :
  il n'envoie jamais rien ; le champ « Envoi d'un SMS à votre propre numéro » reste à remplir,
  avec un rappel de `bsms send`.
- Q: Où vont, dans l'issue, les informations relevées sans champ dédié (profils, dossiers,
  constructeur, type, batterie, réception) ? → A: Dans un nouveau champ `rapport` (« Rapport
  bsms compat », bloc texte) ajouté au formulaire ; « Détails ou erreurs » ne reçoit que les
  raisons d'échec.
- Q: En plus du lien vers une nouvelle issue pré-remplie, faut-il indiquer l'issue de famille
  du téléphone (#29–#42) ou produire un rapport Markdown à y coller ? → A: Non ; seul le lien
  vers une nouvelle issue pré-remplie est produit (ni renvoi vers l'issue de famille, ni
  Markdown dédié).
- Q: Faut-il une option `--open` pour ouvrir le lien dans le navigateur ? → A: Non ; le lien
  est seulement affiché, la commande ne lance jamais de navigateur.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Produire un retour de compatibilité en une commande (Priority: P1)

Un testeur vient d'appairer son téléphone. Il tape `bsms compat`. bsms vérifie, sans rien
envoyer, que le téléphone est vu, que l'accès aux messages fonctionne et que la boîte de
réception est lisible. Il relève ce qui est connu localement : marque (identifiant constructeur
annoncé en Bluetooth), type d'appareil, profils Bluetooth annoncés (accès aux messages, contacts,
etc.), dossiers de messages visibles, batterie, versions de bsms et de BlueZ, distribution Linux
et environnement de bureau. Il demande ensuite le modèle exact (en proposant le nom Bluetooth
comme valeur par défaut) et la version d'Android et de la surcouche. Il affiche enfin le rapport
et un lien vers une issue « Retour de compatibilité » déjà remplie.

**Why this priority**: c'est tout l'intérêt de la commande : transformer dix minutes de
recopie en une minute, pour obtenir plus de retours et de meilleure qualité.

**Independent Test**: avec un faux téléphone, lancer `bsms compat` en répondant aux deux
questions : le rapport contient les informations relevées et les réponses, et le lien affiché
ouvre le formulaire avec ces champs remplis.

**Acceptance Scenarios**:

1. **Given** un téléphone appairé et joignable, **When** l'utilisateur lance `bsms compat` et
   répond aux questions, **Then** le rapport indique « apparaît dans bsms devices : oui »,
   « bsms check : OK », la lisibilité de la réception, les profils annoncés, la marque, les
   versions, et se termine par le lien pré-rempli ; aucun SMS n'est envoyé ni marqué comme lu.
2. **Given** le nom Bluetooth « Galaxy S23 », **When** la question du modèle s'affiche, **Then**
   elle propose « Galaxy S23 » comme valeur par défaut, que l'utilisateur valide d'Entrée ou
   remplace.
3. **Given** un identifiant constructeur connu (ex. Samsung), **When** le rapport s'affiche,
   **Then** la marque est renseignée par son nom ; inconnu, il est donné tel quel (ex.
   `0x1234`) et la marque est demandée.

---

### User Story 2 - Un retour utile même quand ça ne marche pas (Priority: P1)

Le testeur dont le téléphone n'est pas compatible, ou mal réglé, est celui dont le retour
compte le plus. `bsms compat` ne s'arrête pas à la première erreur : il note chaque
vérification comme réussie, échouée (avec le message d'erreur utile) ou non testée, et produit
quand même le rapport et le lien.

**Why this priority**: un tableau de compatibilité qui n'a que des succès ne sert à rien ; les
échecs (« ❌ ne fonctionne pas ») doivent être aussi faciles à signaler.

**Independent Test**: avec un faux téléphone qui refuse l'accès aux messages, `bsms compat`
produit un rapport où `bsms check` est « Échec » avec la raison, et un lien pré-rempli.

**Acceptance Scenarios**:

1. **Given** aucun téléphone appairé compatible, **When** l'utilisateur lance `bsms compat`,
   **Then** le rapport indique « apparaît dans bsms devices : non », les vérifications
   suivantes « non testé », et le lien est quand même proposé.
2. **Given** l'accès aux messages refusé sur le téléphone, **When** `bsms compat` s'exécute,
   **Then** `bsms check` est « Échec » avec le message d'erreur (sans adresse Bluetooth ni
   numéro) et le conseil correspondant (activer « Accès aux messages »).
3. **Given** plusieurs téléphones compatibles, **When** `--device` n'est pas donné, **Then**
   la commande demande lequel tester (ou échoue avec le code 2 hors terminal) comme les autres
   commandes.

---

### User Story 3 - Confidentialité garantie (Priority: P1)

Le rapport est destiné à être publié sur un dépôt public. Il ne contient jamais l'adresse
Bluetooth, ni numéro de téléphone, ni contenu ou expéditeur de SMS, ni nom de contact, ni nom
d'utilisateur ou de machine. Le nom Bluetooth n'y figure que si l'utilisateur l'a validé comme
modèle. bsms ne contacte aucun service : le lien est seulement affiché.

**Why this priority**: l'outil promet de protéger les données personnelles (principe II) et
de ne rien envoyer sur le réseau (principe I).

**Independent Test**: sur un faux téléphone dont le nom contient un prénom fictif et dont la
boîte contient des SMS fictifs, aucune adresse, aucun numéro, aucun texte, aucun prénom (si le
nom n'a pas été validé) n'apparaît dans le rapport, le JSON ni le lien.

**Acceptance Scenarios**:

1. **Given** un nom Bluetooth « Téléphone de Alice », **When** l'utilisateur remplace le modèle
   proposé par « Pixel 8a », **Then** « Alice » n'apparaît nulle part dans la sortie.
2. **Given** `bsms compat` lancé, **When** il se termine, **Then** aucune connexion réseau n'a
   été ouverte et aucun navigateur n'a été lancé (le lien est seulement affiché).

---

### User Story 4 - Sans questions, pour les scripts (Priority: P2)

Hors terminal (entrée non interactive), ou avec les options `--model`, `--android` et
`--brand`, `bsms compat` ne pose aucune question. Avec `--json`, il produit le rapport sous
forme d'objet structuré, lien compris.

**Why this priority**: utile pour automatiser des tests sur plusieurs machines, mais
secondaire face au testeur humain.

**Independent Test**: `bsms compat --model "Pixel 8a" --android "Android 15" --json </dev/null`
sort un objet JSON valide sans rien demander.

**Acceptance Scenarios**:

1. **Given** l'entrée n'est pas un terminal et aucune option n'est donnée, **When**
   `bsms compat` s'exécute, **Then** il ne pose aucune question, laisse modèle et Android vides
   dans le rapport, et le lien laisse ces champs à remplir dans le formulaire.
2. **Given** `--json`, **When** la commande se termine, **Then** la sortie standard contient un
   unique objet JSON avec les vérifications, les informations relevées, les réponses et le lien.

---

### Edge Cases

- Bluetooth éteint ou service BlueZ absent : le rapport le dit, les vérifications liées au
  téléphone sont « non testé », le lien reste proposé.
- Téléphone appairé mais hors de portée : « apparaît dans bsms devices : oui », `bsms check` en
  « Échec » avec la raison.
- Identifiant constructeur absent : marque demandée à l'utilisateur.
- Batterie inconnue : ligne omise.
- Nom Bluetooth vide : aucune valeur proposée pour le modèle.
- Réponse libre très longue ou avec caractères spéciaux : tronquée à une longueur raisonnable et
  correctement encodée dans le lien.
- Lien trop long pour un navigateur : les détails d'erreur sont raccourcis en priorité, puis
  le champ `rapport`, jamais les champs obligatoires.
- Mode démo ou base de démo : la commande refuse de produire un retour de compatibilité
  pour le téléphone simulé.
- `--mask` : sans effet sur le rapport, qui ne contient déjà aucune donnée personnelle.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: `bsms compat` MUST effectuer, sans envoyer de SMS ni modifier l'état des messages
  du téléphone, les vérifications : téléphone visible (équivalent de `bsms devices`), accès aux
  messages (équivalent de `bsms check`) et lecture de la boîte de réception (nombre de messages
  seulement).
- **FR-002**: Chaque vérification MUST avoir un résultat parmi « OK », « Échec » (avec une
  raison lisible) et « Non testé » ; un échec MUST NOT interrompre la production du rapport.
- **FR-003**: Le rapport MUST contenir, quand ils sont connus localement : marque (identifiant
  constructeur Bluetooth traduit en nom pour les constructeurs courants, sinon l'identifiant
  brut), type d'appareil, profils Bluetooth annoncés (nommés), dossiers de messages visibles,
  batterie, version de bsms, version de BlueZ, distribution Linux, environnement de bureau.
- **FR-004**: La commande MUST demander, en terminal interactif : le modèle exact (valeur par
  défaut : le nom Bluetooth, s'il existe), la version d'Android et de la surcouche, et la marque
  si elle n'a pas été déduite ; une réponse vide MUST laisser le champ vide.
- **FR-005**: Les options `--brand`, `--model` et `--android` MUST fournir ces réponses sans
  question ; hors terminal, aucune question MUST NOT être posée.
- **FR-006**: Le rapport MUST NOT contenir d'adresse Bluetooth, de numéro, de contenu ou
  d'expéditeur de SMS, de nom de contact, de nom d'utilisateur ni de nom de machine ; le nom
  Bluetooth MUST n'y figurer que comme modèle validé par l'utilisateur.
- **FR-007**: La commande MUST afficher un lien qui ouvre le formulaire « Retour de
  compatibilité » du dépôt avec les champs correspondants pré-remplis (marque, modèle, Android,
  distribution, bureau, BlueZ, bsms, devices, check, détails, rapport) ; le champ `rapport`
  reçoit en bloc texte les informations relevées sans champ dédié (profils, dossiers,
  constructeur, type, batterie, réception) et « Détails ou erreurs » seulement les raisons
  d'échec ; le résultat de l'envoi à
  soi-même et le nom du réglage MUST rester à remplir par l'utilisateur, sauf s'il les a
  fournis.
- **FR-008**: La commande MUST NOT ouvrir de connexion réseau ni lancer de navigateur ; le lien
  est seulement affiché (aucune option `--open`).
- **FR-009**: `--json` MUST produire un unique objet contenant les vérifications, les
  informations relevées, les réponses et le lien.
- **FR-010**: Le lien MUST rester utilisable (longueur bornée) : les détails d'erreur sont
  raccourcis en premier, puis le champ `rapport`.
- **FR-011**: La commande MUST sortir avec le code 0 quand le rapport est produit, y compris
  quand des vérifications échouent ; 2 pour une erreur d'usage (option inconnue, plusieurs
  téléphones sans `--device` hors terminal).
- **FR-012**: La commande MUST refuser de produire un retour pour le téléphone simulé du mode démo
  (message d'erreur en français, code de sortie 1, comme les autres refus liés à la base de démo).
- **FR-013**: L'aide de la commande, le README et COMPATIBILITE.md (section « Contribuer ») MUST
  présenter `bsms compat` comme la façon recommandée de donner un retour.
- **FR-014**: `bsms compat` MUST NOT envoyer de SMS, même de test : le champ « Envoi d'un SMS
  à votre propre numéro » reste à remplir dans le formulaire, et le rapport rappelle la commande
  `bsms send` à lancer vers son propre numéro pour le compléter.

### Key Entities

- **Rapport de compatibilité** : les vérifications, les informations relevées, les réponses de
  l'utilisateur et le lien ; ne contient aucune donnée personnelle.
- **Vérification** : un nom (devices, check, réception), un résultat (OK, Échec, Non testé) et
  une raison en cas d'échec.
- **Informations relevées** : ce que la machine et le téléphone exposent sans rien demander
  (marque, type, profils, dossiers, batterie, versions, distribution, bureau).
- **Réponses** : marque (si nécessaire), modèle, version d'Android et surcouche.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Un testeur produit un retour de compatibilité complet en moins de 2 minutes, avec
  au plus 3 questions et sans rien recopier à la main.
- **SC-002**: 100 % des champs du formulaire connus localement sont pré-remplis dans le lien.
- **SC-003**: Aucun rapport, JSON ou lien ne contient d'adresse Bluetooth, de numéro, de texte
  de SMS, de nom d'utilisateur ou de machine (vérifié par les tests sur données fictives).
- **SC-004**: Un téléphone qui échoue à une vérification donne quand même un rapport et un lien
  dans 100 % des cas.
- **SC-005**: Aucune connexion réseau n'est ouverte et aucun SMS n'est envoyé ni marqué lu par
  la commande.

## Assumptions

- Le formulaire `.github/ISSUE_TEMPLATE/compatibilite.yml` reste la cible ; ses identifiants de
  champs servent au pré-remplissage ; cette fonctionnalité y ajoute le champ facultatif
  `rapport` (« Rapport bsms compat », bloc texte), rempli par le lien ou collé à la main.
- La table des constructeurs se limite aux marques de COMPATIBILITE.md (Samsung, Google,
  Fairphone, Motorola, Nokia/HMD, Sony, Nothing, Xiaomi, OnePlus/Oppo/Realme, Vivo, Honor,
  Huawei, Apple) ; les autres restent sous forme d'identifiant.
- Le modèle commercial exact (ex. SM-S911B) et la version d'Android ne sont pas exposés en
  Bluetooth : ils sont toujours demandés.
- L'environnement de bureau est déduit des variables d'environnement de la session ; absent
  (serveur, SSH), il est laissé vide.
- Les tests utilisent un faux téléphone et ne contactent aucun appareil (principe IV).
