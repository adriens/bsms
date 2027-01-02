# Feature Specification: Historique SMS du téléphone (envoyés et reçus) dans bsms

**Feature Branch**: `032-phone-sms-history`

**Created**: 2027-01-02

**Status**: Draft

**Input**: User description: #142 : importer tout l'historique SMS du téléphone (reçus et
envoyés, y compris antérieurs à bsms ou tapés à la main) pour le reporting (CRM ou autre), et
synchroniser en continu les SMS envoyés depuis le téléphone, comme les reçus.

## Contexte

- Les SMS **reçus** sont déjà relevés en continu par `serve` (et `inbox fetch`), avec
  rattrapage après coupure et sans doublon. Au-delà de `inbox.live_window` (24 h), ils sont
  rangés sans rien déclencher (031).
- Les SMS **envoyés** ne sont connus de bsms que s'il les a envoyés lui-même. Ceux tapés sur le
  téléphone, ou envoyés avant bsms, sont absents : les rapports par contact sont incomplets.
- Le téléphone garde ses SMS envoyés dans son dossier « envoyés », lisible en Bluetooth, en
  lecture seule. Les SMS envoyés par bsms y figurent aussi.
- Les rapports (vues de reporting lues par DuckDB, Metabase…) couvrent déjà reçus et envoyés ;
  la conservation est illimitée par défaut.
- Deux chemins, deux comportements (décision #142) :
  - **direct** : relève continue de `serve` et rattrapage après coupure → les déclencheurs
    habituels, dans la limite de `inbox.live_window` ;
  - **import d'historique** : rangement silencieux, sans aucun déclencheur, un seul
    récapitulatif.

## Clarifications

### Session 2027-01-02

- Q: Forme de la commande d'import ? → A: commande dédiée `bsms import phone`, `--since all`
  (défaut) ou une durée (`100d`…).
- Q: Activation de la synchro continue des envoyés ? → A: automatique avec `inbox.enabled`.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Importer tout l'historique du téléphone pour le reporting (Priority: P1)

L'utilisateur installe bsms sur un téléphone qui a des années de SMS. Il lance l'import une
fois : tous les SMS reçus et envoyés du téléphone entrent dans la base, rattachés à ses
contacts, avec leur vraie date. Son rapport par contact couvre tout l'historique, avant et
après bsms, sans double comptage. Rien ne se déclenche (ni notification, ni relais mesh, ni
fichier, ni STOP appliqué) et rien ne change sur le téléphone.

**Why this priority**: c'est la finalité de #142 (reporting CRM complet) ; sans elle, les
rapports ignorent tout ce qui précède bsms.

**Independent Test**: téléphone simulé avec 300 reçus et 200 envoyés sur 3 ans, dont 20
envoyés par bsms ; après l'import, les rapports comptent 300 reçus et 200 envoyés, l'origine
distingue bsms et téléphone, un seul événement récapitulatif est consigné.

**Acceptance Scenarios**:

1. **Given** un téléphone avec des SMS envoyés et reçus antérieurs à bsms, **When** l'import
   est lancé, **Then** chacun est rangé avec sa date réelle, son correspondant rattaché au
   contact de même numéro, et l'origine « téléphone ».
2. **Given** des SMS envoyés par bsms et donc aussi présents dans le dossier « envoyés » du
   téléphone, **When** l'import les lit, **Then** ils ne sont pas ajoutés une seconde fois.
3. **Given** un import déjà fait, **When** il est relancé, **Then** rien de neuf n'est ajouté.
4. **Given** d'anciens SMS « STOP » parmi les reçus importés, **When** l'import se termine,
   **Then** aucun n'est appliqué ; le résumé les liste (numéro, date) pour décision manuelle.
5. **Given** un historique de plusieurs milliers de SMS, **When** l'import tourne, **Then** il
   avance par lots avec une progression visible, et un arrêt en cours reprend sans trou ni
   doublon à la relance.
6. **Given** l'import terminé, **When** l'utilisateur consulte les SMS reçus importés,
   **Then** ils sont déjà lus, absents de `inbox.file`, et le journal ne contient qu'un
   événement récapitulatif (compteurs seulement).

---

### User Story 2 - Suivre en continu les SMS envoyés depuis le téléphone (Priority: P2)

L'utilisateur tape parfois un SMS directement sur son téléphone. Avec `serve` en marche, ce
SMS apparaît dans l'historique bsms des envoyés peu après, comme un reçu, même après un arrêt
du service, du téléphone ou du PC (rattrapage).

**Why this priority**: sans elle, l'historique se dégrade dès le lendemain de l'import.

**Independent Test**: `serve` tourne, un SMS est « tapé » sur le téléphone simulé ; il
apparaît dans l'historique en moins d'une période de relève, avec l'origine « téléphone » et un
événement ; un SMS envoyé par bsms n'y apparaît pas en double.

**Acceptance Scenarios**:

1. **Given** la synchro des envoyés active, **When** un SMS est envoyé depuis le téléphone,
   **Then** il est rangé à la relève suivante avec l'origine « téléphone » et un événement.
2. **Given** `serve` arrêté une nuit, **When** il redémarre, **Then** les SMS envoyés pendant
   l'arrêt sont rattrapés ; ceux au-delà de `inbox.live_window` sont rangés sans événement
   individuel (un récapitulatif), comme les reçus.
3. **Given** un SMS envoyé par bsms, **When** la relève lit le dossier « envoyés », **Then** il
   est rapproché du SMS bsms existant et rien n'est ajouté.
4. **Given** le point de départ de la synchro, **When** elle commence, **Then** elle ne remonte
   pas avant lui : l'historique antérieur passe par l'import (US1).

---

### User Story 3 - Distinguer l'origine et les deux dates dans les rapports (Priority: P3)

L'analyste veut savoir, pour chaque SMS, s'il vient de bsms ou du téléphone, quand il a
réellement été envoyé ou reçu, et quand bsms l'a pris en charge (vécu en direct ou rattrapé).

**Why this priority**: affine le reporting ; US1 et US2 apportent déjà les données.

**Independent Test**: les sorties JSON, CSV et les vues de reporting exposent l'origine et les
deux dates pour les envoyés comme pour les reçus.

**Acceptance Scenarios**:

1. **Given** des envoyés bsms et téléphone, **When** l'historique est listé ou exporté,
   **Then** chaque SMS porte son origine (`bsms` ou `téléphone`), filtrable.
2. **Given** un SMS importé, **When** il est exporté, **Then** sa date réelle et sa date de
   prise en charge sont présentes et distinctes.

---

### Edge Cases

- SMS long (plus de 3 parties) tapé sur le téléphone : rangé entier, même si bsms lui-même
  n'envoie pas plus de 3 parties.
- SMS envoyé à plusieurs destinataires depuis le téléphone : un SMS par destinataire.
- MMS ou message sans texte dans le dossier « envoyés » : ignoré et compté comme tel.
- Brouillons et SMS en échec côté téléphone : hors du dossier « envoyés », ignorés.
- Même texte envoyé deux fois au même numéro à quelques minutes d'intervalle, dont un seul par
  bsms : un seul rapprochement, l'autre est rangé comme SMS du téléphone.
- Numéro local ou international : rapproché du contact après normalisation (`country`).
- Correspondant alphanumérique ou code court : rangé, sans contact.
- Téléphone hors de portée pendant l'import : arrêt propre, reprise sans trou à la relance.
- Import pendant qu'un `serve` tourne : même règle que `inbox fetch` (refusé, code 1).
- Base en démo : pas d'import d'un vrai téléphone.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: bsms MUST importer, à la demande, tout l'historique SMS du téléphone, reçus et
  envoyés, par une commande dédiée `bsms import phone`. `--since` borne la profondeur : `all`
  (tout, par défaut) ou une durée (`100d`, `72h`, même format que `inbox fetch --since`) ;
  une valeur invalide est refusée (code 2).
- **FR-002**: L'import MUST être silencieux : aucun événement par SMS, aucun relais mesh, aucune
  ligne `inbox.file`, aucune notification, aucun STOP appliqué ; les reçus importés arrivent
  lus. Un seul événement `history_imported` (compteurs uniquement) par import.
- **FR-003**: Le résumé de l'import MUST lister les demandes STOP trouvées parmi les reçus
  importés (numéro, date), sans les appliquer.
- **FR-004**: Chaque SMS MUST être rangé une seule fois : rejouer l'import ou la relève n'ajoute
  rien ; un SMS envoyé par bsms, retrouvé dans le dossier « envoyés », est rapproché (même
  numéro, même texte, dates à moins de 10 minutes) et non ajouté.
- **FR-005**: L'import MUST avancer par lots avec une progression visible et reprendre sans trou
  ni doublon après un arrêt.
- **FR-006**: `serve` MUST lire aussi le dossier « envoyés » à chaque relève, avec rattrapage
  après coupure, à partir du point de départ de la synchro (`inbox.since`). Elle est active dès
  que la réception l'est (`inbox.enabled`), sans réglage supplémentaire.
- **FR-007**: Un envoyé du téléphone relevé en direct MUST produire un événement (sans numéro ni
  texte) ; au-delà de `inbox.live_window`, il est rangé sans événement individuel et compté
  dans le récapitulatif, comme un reçu.
- **FR-008**: Chaque envoyé MUST porter son origine (`bsms` ou `téléphone`), sa date réelle
  d'envoi et sa date de prise en charge par bsms.
- **FR-009**: Les envoyés du téléphone MUST apparaître dans l'historique des envoyés, les sorties
  JSON/CSV et les vues de reporting, rattachés au contact de même numéro, avec l'origine
  filtrable ; ils ne sont jamais renvoyés, rejoués ni comptés comme envoyés par bsms.
- **FR-010**: Rien ne MUST être modifié sur le téléphone (lecture seule, aucun marquage lu).
- **FR-011**: Les mesures d'envoi de bsms MUST ne compter que les envoyés de bsms ; les envoyés
  du téléphone ont leur propre compteur.

### Key Entities

- **SMS envoyé** : existant ; gagne une origine (`bsms` / `téléphone`) et une date de prise en
  charge. Un envoyé du téléphone est toujours terminé (`sent`), sans file d'attente active.
- **Trace du dossier « envoyés »** : identifiant du message sur le téléphone, pour ne jamais
  ranger deux fois ; équivalent de la trace des reçus.
- **Import** : exécution ponctuelle ; compteurs (reçus, envoyés, rapprochés, ignorés), liste
  des STOP trouvés, reprise.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Après l'import, un rapport par contact couvre 100 % des SMS du téléphone (reçus et
  envoyés), avant et après bsms, sans aucun SMS compté deux fois.
- **SC-002**: L'import de 5 000 SMS ne produit qu'un seul événement au journal et aucune action
  extérieure (notification, relais, fichier).
- **SC-003**: Un SMS tapé sur le téléphone apparaît dans l'historique bsms en moins d'une
  période de relève (`inbox.interval`) quand `serve` tourne.
- **SC-004**: Relancer l'import ou la relève sur un téléphone inchangé ajoute 0 SMS.

## Assumptions

- Le dossier « envoyés » ne contient que des SMS partis du téléphone (les SMS en échec ou en
  brouillon sont ailleurs) ; l'état rangé est donc « envoyé ».
- Rapprochement bsms ↔ téléphone : même numéro normalisé, même texte, dates à moins de
  10 minutes ; un SMS bsms n'est rapproché qu'une fois.
- La fenêtre `inbox.live_window` (031) s'applique aussi aux envoyés relevés en direct.
- Les métriques d'envoi (`bsms_sms_finished_total`) ne bougent pas à l'import ; une note du
  README l'explique.
- Pas de nouveau droit ni d'appel réseau ; le texte des envoyés reste en base comme celui des
  reçus, jamais dans le journal.
- Dépend de #168 (fait) et de #170 (fait).
