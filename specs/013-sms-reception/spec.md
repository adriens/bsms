# Feature Specification: Réception des SMS (relève de la boîte de réception du téléphone)

**Feature Branch**: `013-sms-reception`

**Created**: 2027-01-01

**Status**: Draft

**Input**: User description: "poll des sms reçus sur le tel" — première étape de la feuille de
route « réception → webhooks → MCP → skill ». `bsms` sait envoyer ; il doit maintenant relever les
SMS reçus par le téléphone appairé, les garder en local et les montrer, pour que les webhooks
(feature suivante) puissent réagir à un SMS entrant.

## Clarifications

### Session 2027-01-01

- Q: La réception est-elle active par défaut ? → A: Non : désactivée par défaut, y compris après mise à jour ; l'utilisateur l'active explicitement par un réglage.
- Q: Que faire des SMS déjà présents sur le téléphone à l'activation ? → A: Seuls les SMS reçus après l'activation sont enregistrés ; une option explicite de la relève ponctuelle permet d'importer en plus une période passée.
- Q: Les SMS reçus apparaissent-ils dans la console terminal et le tableau de bord web ? → A: Oui pour la console (onglet « Reçus » : liste, détail, filtre par expéditeur) ; sur le web, seulement une carte « SMS reçus 24 h » au tableau de bord, sans page dédiée.
- Q: Un « STOP » reçu d'un contact le marque-t-il comme refusant les SMS ? → A: Pas automatiquement : le SMS est signalé « demande de désinscription » (liste, détail, console, JSON) et une commande explicite enregistre le refus sur la fiche du contact.
- Q: bsms suit-il l'état lu / non lu des SMS reçus ? → A: Oui, localement seulement (jamais sur le téléphone) : un SMS est non lu jusqu'à l'ouverture de son détail (`inbox show` ou console) ; compteur de non-lus dans la console et filtre `--unread`.
- Q: Peut-on relever en continu depuis la CLI, sans `serve` ? → A: Oui : `inbox fetch --watch [--interval <durée>]` relève en boucle au premier plan et affiche chaque nouveau SMS dès sa relève (une ligne JSON par SMS avec `--json`) jusqu'à Ctrl-C ; refusé (code 1) si un `serve` relève déjà la même base.
- Q: Sous quel nom regrouper la réception dans la CLI ? → A: `bsms inbox` : `inbox fetch [--since <durée>]` (relève ponctuelle), `inbox list`, `inbox show <id>`, `inbox stop <id>` (appliquer une demande de désinscription), `inbox purge` (effacement) ; réglages `inbox.enabled`, `inbox.interval`, `inbox.retention`.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Recevoir les SMS pendant que `bsms serve` tourne (Priority: P1)

L'utilisateur a `bsms serve` lancé en permanence. Quand quelqu'un écrit au téléphone, `bsms`
relève le SMS lors de sa relève suivante, l'enregistre dans sa base locale et note dans son
journal qu'un SMS est arrivé, sans en écrire l'expéditeur ni le texte. La relève se fait entre
deux envois : elle ne retarde jamais un SMS urgent et ne coupe jamais un transfert.

**Why this priority**: c'est le socle : sans relève, ni consultation, ni webhooks, ni outils pour
agents ne peuvent exister.

**Independent Test**: avec `bsms serve` lancé et un téléphone appairé, envoyer un SMS au téléphone
depuis un autre appareil : en moins de deux minutes, `bsms inbox list` le montre.

**Acceptance Scenarios**:

1. **Given** `bsms serve` lancé avec la réception active, **When** le téléphone reçoit un SMS,
   **Then** le SMS est enregistré dans la base locale à la relève suivante (au plus un intervalle
   de relève plus tard, téléphone joignable), et le journal note « SMS reçu » avec un identifiant
   local, sans numéro ni texte.
2. **Given** un SMS déjà enregistré, **When** les relèves suivantes le retrouvent sur le téléphone,
   **Then** il n'est jamais enregistré une deuxième fois.
3. **Given** des SMS en attente d'envoi dans la file, **When** l'heure d'une relève arrive,
   **Then** les envois passent d'abord ; la relève attend que le téléphone soit libre.
4. **Given** le téléphone injoignable, **When** une relève échoue, **Then** `serve` continue de
   tourner, réessaie à la relève suivante et ne perd aucun SMS reçu entre-temps (ils seront relevés
   au retour du téléphone, tant qu'ils sont encore sur le téléphone).
5. **Given** la réception active, **When** `bsms` relève les SMS, **Then** il ne supprime, ne
   déplace et ne marque comme lu aucun message sur le téléphone.

---

### User Story 2 - Consulter les SMS reçus (Priority: P1)

L'utilisateur liste les SMS reçus, du plus récent au plus ancien, avec l'expéditeur affiché par
son nom quand il est dans le carnet (alias et nom), sinon par son numéro. Il peut filtrer par
expéditeur et par date, voir un SMS en entier, et obtenir la même chose en JSON pour un script.
Un script local peut aussi les lire via l'API de `bsms serve`.

**Why this priority**: recevoir sans pouvoir lire n'a aucune valeur ; c'est aussi la preuve que
la relève fonctionne.

**Independent Test**: sur une base contenant des SMS reçus, `bsms inbox list`, `bsms inbox show
<id>` et la requête authentifiée sur l'API renvoient les mêmes SMS.

**Acceptance Scenarios**:

1. **Given** des SMS reçus, **When** l'utilisateur lance `bsms inbox list`, **Then** il voit pour
   chacun : identifiant local, date de réception, expéditeur (alias et nom si connu du carnet, sinon
   numéro) et le début du texte.
2. **Given** des SMS de plusieurs expéditeurs, **When** il filtre par alias, groupe ou numéro et par
   période, **Then** seuls les SMS correspondants s'affichent.
3. **Given** un SMS reçu, **When** il lance `bsms inbox show <id>`, **Then** il voit le texte
   complet, l'expéditeur (numéro, alias, nom, identifiant client s'il existe) et la date.
4. **Given** l'option JSON, **When** il liste ou affiche des SMS, **Then** la sortie est un JSON
   stable, utilisable par un script.
5. **Given** `bsms serve` lancé, **When** un script local appelle l'API des SMS reçus avec les
   identifiants, **Then** il obtient la liste (paginée, filtrable comme la CLI) ; sans
   identifiants, la requête est refusée.
6. **Given** un identifiant inexistant, **When** il lance `bsms inbox show`, **Then** la commande
   l'indique et sort avec le code 1.
7. **Given** la console terminal ouverte, **When** l'utilisateur passe à l'onglet « Reçus »,
   **Then** il voit la liste des SMS reçus (plus récents en haut), peut ouvrir le détail d'un SMS et
   filtrer par expéditeur ; un SMS relevé pendant que la console est ouverte apparaît sans relancer.
8. **Given** le tableau de bord web, **When** l'utilisateur l'ouvre, **Then** une carte « SMS reçus
   24 h » donne le nombre de SMS reçus sur 24 h (avec l'écart à la période précédente), sans aucun
   numéro ni texte.

---

### User Story 3 - Relever à la demande, sans `serve` (Priority: P2)

L'utilisateur qui ne fait pas tourner `serve` relève les SMS reçus quand il le veut, en une
commande, comme il lance une passe d'envoi. La commande dit combien de nouveaux SMS ont été
enregistrés.

**Why this priority**: tout le monde ne garde pas `serve` lancé ; la relève ponctuelle sert aussi
au diagnostic.

**Independent Test**: sans `serve`, envoyer un SMS au téléphone puis lancer la commande de relève :
elle annonce « 1 nouveau SMS » et `bsms inbox list` le montre.

**Acceptance Scenarios**:

1. **Given** la réception activée et de nouveaux SMS sur le téléphone, **When** l'utilisateur lance la relève, **Then** la
   commande les enregistre et affiche le nombre de nouveaux SMS ; code 0.
2. **Given** aucun nouveau SMS, **When** il lance la relève, **Then** elle affiche « aucun nouveau
   SMS » ; code 0.
3. **Given** le téléphone injoignable, **When** il lance la relève, **Then** elle échoue avec un
   message qui dit quoi vérifier ; code 1.
4. **Given** la réception désactivée, **When** il lance la relève, **Then** elle refuse et
   indique comment activer la réception ; code 1.
5. **Given** la réception activée hier et un SMS reçu il y a trois jours, **When** il lance la
   relève avec l'import explicite des 7 derniers jours, **Then** ce SMS est enregistré, une seule
   fois même si la commande est relancée.
6. **Given** un envoi ou une relève déjà en cours (autre commande ou `serve`), **When** il lance la
   relève, **Then** elle attend le téléphone dans la limite du délai habituel, ou indique que le
   téléphone est occupé.

---

### User Story 4 - Garder la maîtrise des SMS stockés (Priority: P2)

Les SMS reçus contiennent des données de tiers. L'utilisateur choisit s'il les conserve et
combien de temps, et peut les effacer.

**Why this priority**: principe II de la constitution (données personnelles protégées).

**Independent Test**: régler la durée de conservation à 1 jour sur une base de test contenant des
SMS de plus d'un jour : ils disparaissent au prochain nettoyage ; la commande d'effacement vide
les SMS reçus après confirmation.

**Acceptance Scenarios**:

1. **Given** la conservation par défaut (30 jours), **When** un SMS reçu a plus de 30 jours,
   **Then** il est supprimé de la base locale au nettoyage suivant (jamais du téléphone).
2. **Given** une durée de conservation de 0, **When** le nettoyage passe, **Then** rien n'est
   supprimé (conservation illimitée, choix explicite).
3. **Given** des SMS reçus, **When** l'utilisateur demande l'effacement de tous les SMS reçus (ou
   d'une période), **Then** une confirmation est demandée (sauf option de confirmation explicite)
   et les SMS sont supprimés de la base locale seulement.
4. **Given** la réception désactivée, **When** `serve` tourne, **Then** aucun SMS n'est relevé.

---

### User Story 5 - Voir des SMS entrants dans la démo (Priority: P3)

Dans `bsms demo`, le téléphone simulé reçoit aussi des SMS fictifs (réponses des contacts fictifs,
« STOP », numéros inconnus), pour montrer la réception sans téléphone.

**Why this priority**: cohérence avec la démo (feature 011), utile aux démonstrations et aux
tests des futurs webhooks ; non indispensable pour recevoir.

**Independent Test**: lancer `bsms demo`, attendre deux minutes : `bsms inbox list` sur la base de
démo montre des SMS reçus fictifs.

**Acceptance Scenarios**:

1. **Given** `bsms demo` lancé, **When** quelques minutes passent, **Then** des SMS reçus fictifs
   apparaissent dans la base de démo, avec des expéditeurs du carnet fictif et quelques inconnus.
2. **Given** la démo, **When** l'utilisateur consulte les SMS reçus (CLI, API), **Then** ils
   portent la même mention de simulation que le reste de la démo.

---

### Edge Cases

- SMS long reçu en plusieurs parties : il est enregistré comme un seul SMS si le téléphone le
  présente ainsi ; sinon chaque partie est un SMS (pas de réassemblage par `bsms`).
- SMS dont l'expéditeur n'est pas un numéro (nom alphanumérique d'un opérateur ou d'un service,
  ex. « INFO ») : enregistré avec cet expéditeur tel quel, jamais rapproché du carnet.
- Numéro reçu sous une autre forme que celle du carnet (avec ou sans indicatif) : rapproché du
  contact par la même normalisation que l'envoi.
- Le même numéro figure sur plusieurs contacts : l'expéditeur est affiché comme ambigu (tous les
  alias), sans en choisir un.
- SMS supprimé du téléphone avant d'avoir été relevé : il n'est jamais connu de `bsms` (limite
  assumée).
- SMS déjà enregistré puis supprimé du téléphone : il reste dans la base locale jusqu'à la fin de
  sa durée de conservation.
- Le téléphone renumérote ses messages (redémarrage, changement de téléphone) : aucun SMS n'est
  dupliqué.
- Boîte de réception du téléphone très volumineuse (milliers de SMS) : la relève reste bornée en
  durée et ne bloque pas les envois plus qu'un envoi ordinaire.
- Téléphone qui ne permet pas de lire la boîte de réception (accès refusé, fonction absente) :
  message clair qui dit quoi autoriser sur le téléphone ; l'envoi continue de fonctionner.
- MMS ou messages sans texte : ignorés (hors périmètre).
- Texte contenant des caractères spéciaux, emojis : conservé et affiché à l'identique.
- « STOP » d'un numéro inconnu du carnet ou d'un contact ambigu : signalé comme demande de
  désinscription, mais la commande d'application refuse (aucun contact unique à marquer) en le
  disant.
- « STOP » d'un contact qui refuse déjà les SMS : signalé, et l'application ne change rien (date du
  refus conservée).
- Mot « stop » au milieu d'une phrase (« on s'arrête au stop ») : pas une demande de désinscription.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: `bsms` MUST relever les SMS de la boîte de réception du téléphone appairé, en
  Bluetooth uniquement, et les enregistrer dans sa base locale.
- **FR-002**: `bsms` MUST NOT modifier la boîte de réception du téléphone : ni suppression, ni
  déplacement, ni changement de l'état lu / non lu.
- **FR-003**: Un SMS reçu MUST être enregistré au plus une fois, même si le téléphone le présente
  à plusieurs relèves ou le renumérote.
- **FR-004**: Chaque SMS reçu enregistré MUST porter : un identifiant local stable, l'expéditeur
  tel que reçu, la date de réception indiquée par le téléphone, la date d'enregistrement par
  `bsms`, le texte et l'état local lu / non lu.
- **FR-004a**: Un SMS reçu MUST être « non lu » à son enregistrement et passer « lu » quand son
  détail est ouvert (`inbox show` ou détail dans la console) ; la liste et la sortie JSON MUST NOT
  le marquer lu. Cet état est local : il MUST NOT être reporté sur le téléphone (FR-002). La liste
  MUST offrir un filtre « non lus » (`--unread`) et la console MUST afficher le nombre de non-lus.
- **FR-005**: Quand `serve` tourne et que la réception est active, `bsms` MUST relever la boîte de
  réception à intervalle régulier ; l'intervalle MUST avoir une valeur par défaut (60 s) et être
  réglable.
- **FR-006**: La relève MUST partager l'accès au téléphone avec l'envoi : elle MUST NOT
  interrompre un transfert, et les envois en attente MUST passer avant elle.
- **FR-007**: Une relève en échec (téléphone injoignable, accès refusé) MUST NOT arrêter `serve`
  ni l'envoi ; elle MUST être retentée à l'intervalle suivant, et l'échec MUST être journalisé
  sans numéro ni texte.
- **FR-008**: Une commande de relève ponctuelle MUST permettre de relever sans `serve` et MUST
  afficher le nombre de nouveaux SMS enregistrés ; codes de sortie : 0 succès (y compris aucun
  nouveau SMS), 1 échec.
- **FR-008a**: Une option de la relève ponctuelle MUST permettre de relever en continu au premier
  plan (intervalle `inbox.interval` par défaut, modifiable), en affichant chaque nouveau SMS dès
  sa relève, jusqu'à interruption (code 0) ; une relève en échec MUST être signalée sans arrêter
  la boucle ; l'option MUST être refusée (code 1) quand un `serve` relève déjà la même base.
- **FR-009**: Une commande MUST lister les SMS reçus, du plus récent au plus ancien, avec filtres
  par expéditeur (numéro, alias, groupe) et par période, une limite de nombre, et une sortie JSON.
- **FR-010**: Une commande MUST afficher un SMS reçu en entier par son identifiant local, avec une
  sortie JSON.
- **FR-011**: L'expéditeur MUST être rapproché du carnet à l'affichage (alias, nom, identifiant
  client), avec la même normalisation de numéro que l'envoi ; un expéditeur ambigu MUST être
  signalé comme tel ; un expéditeur non numérique MUST être affiché tel quel.
- **FR-012**: `bsms serve` MUST exposer en lecture les SMS reçus à travers l'API locale existante,
  avec la même authentification, la même boucle locale et les mêmes filtres que la CLI.
- **FR-012a**: La console terminal MUST offrir un onglet « Reçus » : liste des SMS reçus du plus
  récent au plus ancien, détail d'un SMS, filtre par expéditeur, mise à jour en direct quand de
  nouveaux SMS sont enregistrés.
- **FR-012b**: Le tableau de bord web MUST afficher une carte « SMS reçus 24 h » (nombre et écart à
  la période précédente) ; dans cette feature, les pages web MUST NOT montrer l'expéditeur ni le
  texte d'un SMS reçu.
- **FR-013**: Les SMS reçus MUST être supprimés de la base locale après une durée de conservation
  réglable, 30 jours par défaut ; 0 MUST signifier « conservation illimitée ».
- **FR-014**: Une commande MUST permettre d'effacer les SMS reçus de la base locale (tous ou une
  période), avec confirmation sauf option explicite.
- **FR-014a**: Un SMS reçu dont le texte entier, sans tenir compte de la casse, des accents, de la
  ponctuation ni des espaces autour, est un mot-clé de désinscription (« STOP », « STOP SMS »,
  « ARRET », « ARRÊT », « DESABONNER », « UNSUBSCRIBE ») MUST être signalé « demande de
  désinscription » dans la liste, le détail, la console et la sortie JSON.
- **FR-014b**: `bsms` MUST NOT modifier le carnet de lui-même à la réception d'un tel SMS. Une
  commande explicite MUST permettre d'appliquer la demande : elle enregistre le refus des SMS sur
  la fiche du contact correspondant (feature 012), avec la date du SMS reçu comme date du refus ;
  elle MUST refuser si l'expéditeur est inconnu ou ambigu, et ne rien changer si le contact refuse
  déjà.
- **FR-015**: La réception MUST pouvoir être activée et désactivée par un réglage persistant ;
  elle MUST être désactivée par défaut (y compris après mise à jour) : aucun SMS n'est relevé tant
  que l'utilisateur ne l'a pas activée explicitement. La relève ponctuelle (FR-008) sur une
  réception désactivée MUST refuser en indiquant comment l'activer (code 1).
- **FR-016**: Par défaut, `bsms` MUST n'enregistrer que les SMS reçus après le moment de
  l'activation ; les SMS déjà présents sur le téléphone sont ignorés. La relève ponctuelle MUST
  offrir une option explicite pour importer en plus une période passée (ex. `--since 7d`), sans
  jamais dupliquer un SMS déjà enregistré. Désactiver puis réactiver la réception déplace le point
  de départ au nouveau moment d'activation.
- **FR-017**: Les journaux (y compris ceux de `serve`, de la console et en JSON) MUST NOT contenir
  le numéro de l'expéditeur ni le texte d'un SMS reçu ; ils MAY contenir l'identifiant local et le
  nombre de SMS relevés.
- **FR-018**: Les SMS reçus MUST être stockés dans la même base locale protégée que les contacts et
  la file (dossier 0700, fichiers 0600).
- **FR-019**: Un échec d'accès à la boîte de réception (fonction refusée ou absente sur le
  téléphone) MUST produire un message en français qui dit quoi faire sur le téléphone.
- **FR-020**: `bsms demo` MUST simuler des SMS reçus fictifs dans la base de démo, sans contacter
  de téléphone, et ils MUST être signalés comme simulés au même titre que le reste de la démo.
- **FR-021**: Les tests automatiques MUST couvrir la relève, la déduplication, le rapprochement du
  carnet et la conservation sans téléphone ni Bluetooth, avec des données fictives uniquement.

### Key Entities

- **SMS reçu**: message relevé sur le téléphone. Identifiant local, expéditeur brut (numéro ou nom
  alphanumérique), date de réception (téléphone), date d'enregistrement (`bsms`), texte, indicateur
  « demande de désinscription », état local lu / non lu, et une
  empreinte qui permet de reconnaître un SMS déjà enregistré même s'il est renuméroté.
- **Relève**: une lecture de la boîte de réception. Moment, résultat (réussie, échec et cause),
  nombre de SMS vus et de nouveaux SMS. Sert au journal et au diagnostic, sans contenu.
- **Réglages de réception**: réception active ou non (désactivée par défaut), moment
  d'activation (point de départ de la relève, FR-016), intervalle de relève, durée de
  conservation.
- **Contact** (existant, feature 003/012) : rapproché de l'expéditeur à l'affichage ; aucun lien
  figé, pour qu'une modification du carnet se reflète sur les SMS déjà reçus.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Avec `serve` lancé et le téléphone joignable, un SMS reçu est consultable dans `bsms`
  en moins de 2 minutes avec les réglages par défaut.
- **SC-002**: Sur 100 relèves successives d'une même boîte de réception, aucun SMS n'est enregistré
  deux fois.
- **SC-003**: La relève ne retarde pas le départ d'un SMS urgent mis en file de plus de la durée
  d'une relève, et ne fait échouer aucun envoi.
- **SC-004**: Aucune ligne de journal, quel que soit le format, ne contient un numéro d'expéditeur
  ou un texte de SMS reçu (vérifié par les tests).
- **SC-005**: Aucun message n'est supprimé, déplacé ou marqué lu sur le téléphone par `bsms`
  (vérifié par les tests avec un téléphone simulé qui enregistre toute modification).
- **SC-006**: Un utilisateur trouve tous les SMS d'un contact reçus la semaine passée en une seule
  commande.
- **SC-007**: Un SMS reçu plus vieux que la durée de conservation n'est plus présent dans la base
  locale au plus tard le lendemain de son expiration, tant que `serve` tourne ou qu'une commande
  `bsms` est lancée.

## Assumptions

- Noms retenus (Clarifications) : commandes `bsms inbox fetch|list|show|stop|purge`, réglages
  `inbox.enabled` (FR-015), `inbox.interval` (FR-005), `inbox.retention` (FR-013) ; les mentions
  « relève ponctuelle » (FR-008), « commande d'effacement » (FR-014) et « commande explicite »
  (FR-014b) désignent respectivement `inbox fetch`, `inbox purge` et `inbox stop`.
- Par prudence (hypothèse, à confirmer au plan) : une demande de désinscription d'un contact
  connu, pas encore appliquée par `inbox stop`, n'est pas supprimée par la conservation
  automatique (FR-013) ; seul un effacement explicite (`inbox purge`) la retire. Les autres SMS
  reçus suivent la conservation normale.

- Le téléphone expose sa boîte de réception par le même profil Bluetooth que l'envoi (MAP) et
  l'utilisateur a autorisé l'accès aux messages sur le téléphone ; sinon la réception échoue
  proprement et l'envoi n'est pas affecté.
- La détection se fait par relève périodique (polling). Les notifications instantanées du
  téléphone (MAP MNS) sont hors périmètre et pourront compléter la relève plus tard.
- La relève ne lit que la boîte de réception (pas les SMS envoyés, brouillons ni MMS).
- La date de réception affichée est celle fournie par le téléphone ; `bsms` ne la corrige pas.
- Le réassemblage des SMS longs dépend du téléphone ; `bsms` ne recolle pas les parties.
- Pas de réponse automatique ; la désinscription par « STOP » est seulement signalée et appliquée
  sur commande (FR-014a/b), jamais automatiquement.
- Pas de page web listant les SMS reçus dans cette feature (seulement la carte de compteur) ; une
  page dédiée pourra suivre.
- Pas de notification vers l'extérieur (webhooks) : c'est la feature suivante, qui s'appuiera sur
  les SMS reçus enregistrés ici.
- Une seule instance relève à la fois ; la relève utilise le même verrou que l'envoi.
