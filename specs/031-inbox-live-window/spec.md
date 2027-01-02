# Feature Specification: Fenêtre de déclenchement des SMS rattrapés (`inbox.live_window`)

**Feature Branch**: `031-inbox-live-window`

**Created**: 2027-01-02

**Status**: Draft

**Input**: User description: #170 : après une longue coupure (téléphone absent, service ou PC
arrêté), la synchro rattrape tout, mais ne doit déclencher les actions en direct que pour les
SMS récents. Fenêtre réglable, 24 h par défaut, 0 = toujours déclencher.

## Contexte

- Depuis #168, `serve` relève dès son démarrage et au retour du téléphone, même avec des envois
  en attente : après un arrêt d'une heure, d'une nuit ou de trois semaines, tout ce qui est
  arrivé est rangé en base, sans doublon. La récupération n'a aucune limite d'âge (bornée
  seulement par `inbox.since` et la conservation) et doit le rester.
- Chaque SMS nouvellement rangé déclenche aujourd'hui, quel que soit son âge :
  - l'événement `sms_received`, donc `events --follow`, les notifications de la console (TUI),
    `inbox list --follow`, les logs de `serve` et tout script qui suit le journal ;
  - le relais vers le réseau mesh (réponse ou transfert d'un SMS vers un nœud radio) ;
  - l'ajout d'une ligne dans le fichier `inbox.file`.
- Un SMS vieux de plusieurs jours relayé sur la radio ou notifié comme « nouveau » est du bruit,
  voire une gêne. L'envoi a déjà l'équivalent : un SMS en file expire.
- Le SMS contenant STOP n'est jamais appliqué automatiquement : il est marqué comme demande de
  désinscription, listé et appliqué à la main. Ce n'est pas un déclencheur au sens de cette
  feature.
- Chaque SMS reçu garde deux dates : réception sur le téléphone et prise en charge par bsms.
  Leur écart est l'âge du SMS au moment de la relève.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Rattrapage long sans rafale de déclenchements (Priority: P1)

Le PC est resté éteint deux jours. Au redémarrage, `serve` range tous les SMS arrivés pendant
l'absence. Ceux reçus il y a moins de 24 h au moment de la relève déclenchent tout, comme en
direct. Les plus anciens sont rangés sans rien déclencher ; un seul événement récapitulatif
indique combien ont été rangés en silence et l'âge du plus ancien.

**Why this priority**: c'est le besoin de #170 : un PC peu alimenté, allumé de temps en temps,
ne doit pas relayer ou notifier des SMS périmés.

**Independent Test**: téléphone avec des SMS reçus il y a 3 jours, 2 jours et 1 h ; relève ;
les trois sont en base ; seul celui d'il y a 1 h produit un `sms_received`, une ligne dans
`inbox.file` et un relais mesh ; un événement récapitulatif compte 2 SMS.

**Acceptance Scenarios**:

1. **Given** la fenêtre par défaut (24 h), **When** une relève range un SMS reçu 30 h plus tôt,
   **Then** il est en base avec ses deux dates, non lu, et aucun `sms_received`, aucun relais
   mesh, aucune ligne dans `inbox.file`, aucune notification de la console n'est produit.
2. **Given** la même relève range aussi un SMS reçu 2 h plus tôt, **When** elle se termine,
   **Then** ce SMS-là déclenche tout, comme aujourd'hui.
3. **Given** une relève a rangé N SMS hors fenêtre (N ≥ 1), **When** elle se termine, **Then**
   un seul événement récapitulatif est consigné, avec N et l'âge du plus ancien, sans numéro ni
   texte ; aucun récapitulatif si N = 0.
4. **Given** un SMS hors fenêtre contenant STOP, **When** il est rangé, **Then** il est marqué
   comme demande de désinscription et listé par `inbox list --stop` comme tout autre, et la
   protection mesh (plus de réponses mesh vers ce contact) s'applique.

---

### User Story 2 - Régler la fenêtre (Priority: P2)

L'utilisateur qui n'allume son PC qu'une fois tous les trois jours règle une fenêtre plus
longue, ou 0 pour que tout déclenche toujours. `bsms about` et l'aide de `config` montrent la
valeur en vigueur.

**Why this priority**: 24 h convient au plus grand nombre ; le réglage couvre les autres.

**Independent Test**: `bsms config set inbox.live_window 0` puis relève d'un SMS vieux de
3 jours : il déclenche tout. Valeur invalide : refusée avec un message clair.

**Acceptance Scenarios**:

1. **Given** `inbox.live_window` vaut 0, **When** une relève range un SMS de n'importe quel âge,
   **Then** tout se déclenche, comme avant cette feature.
2. **Given** une valeur invalide (négative, illisible, hors bornes), **When** l'utilisateur la
   règle, **Then** elle est refusée (usage, code 2) avec les bornes dans le message, et la
   valeur précédente reste.
3. **Given** une fenêtre réglée, **When** l'utilisateur lance `bsms about`, **Then** la ligne
   de la réception montre la fenêtre si elle diffère du défaut.

---

### Edge Cases

- **Horloge du téléphone en avance** (date de réception dans le futur) : âge négatif, traité
  comme récent (déclenche).
- **Relève CLI ponctuelle** (`inbox fetch`, y compris `--since 365d`) et `inbox fetch --watch` :
  même règle que `serve`, la fenêtre s'applique à toute relève. Un import du passé par
  `--since` est donc silencieux pour tout ce qui sort de la fenêtre.
- **SMS déjà connu** (doublon rapproché) : rien ne change, il ne déclenchait déjà rien.
- **Relève interrompue** (limite de 200 SMS ou 60 s) : chaque relève émet son propre
  récapitulatif pour ce qu'elle a rangé en silence.
- **Démo** : même règle ; la démo ne produit que des SMS récents, rien ne change pour elle.
- **SMS non lus** : un SMS rangé en silence reste non lu ; la fenêtre ne concerne que les
  déclenchements, pas l'état de lecture.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: Toute relève (serve, `inbox fetch`, `inbox fetch --watch`, démo) DOIT ranger en
  base tous les nouveaux SMS, quel que soit leur âge ; la fenêtre ne limite jamais la
  récupération.
- **FR-002**: Un nouveau SMS dont l'âge à la relève (prise en charge − réception) dépasse
  `inbox.live_window` NE DOIT déclencher ni l'événement `sms_received`, ni le relais mesh, ni
  l'écriture dans `inbox.file`.
- **FR-003**: Un nouveau SMS dans la fenêtre, ou d'âge négatif, DOIT se comporter exactement
  comme aujourd'hui.
- **FR-004**: La détection d'une demande de désinscription (STOP) et la protection mesh qui en
  découle DOIVENT s'appliquer à tout SMS, dans la fenêtre ou non.
- **FR-005**: Une relève ayant rangé au moins un SMS hors fenêtre DOIT consigner un seul
  événement récapitulatif portant le nombre de SMS et l'âge du plus ancien, sans numéro ni
  texte, de niveau information.
- **FR-006**: Le réglage `inbox.live_window` DOIT valoir 24 h par défaut, accepter 0
  (toujours déclencher) ou une durée entre 1 h et 365 jours, et refuser toute autre valeur en
  usage (code 2) avec les bornes dans le message.
- **FR-007**: Le réglage DOIT se gérer comme les autres (`config set/get/unset`, complétion,
  aide de `config`) et apparaître dans `bsms about` (humain et JSON) quand il diffère du
  défaut.
- **FR-008**: Le README (section « Réception des SMS ») et la skill DOIVENT décrire la fenêtre,
  son défaut, le cas du PC allumé de temps en temps et l'événement récapitulatif.
- **FR-009**: Un SMS rangé en silence DOIT rester consultable comme les autres
  (`inbox list`, `inbox show`, API, rapports, non lu).

### Key Entities

- **Réglage `inbox.live_window`** : durée ; 0 ou 1 h à 365 j ; défaut 24 h.
- **Âge à la relève** : date de prise en charge − date de réception d'un SMS ; comparé à la
  fenêtre au moment où le SMS est rangé.
- **Événement récapitulatif** : nouveau nom d'événement du journal ; nombre de SMS rangés en
  silence, âge du plus ancien ; jamais de numéro ni de texte.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Après une coupure de plusieurs jours, 100 % des SMS arrivés sont en base au
  premier rattrapage, et 0 SMS de plus de 24 h ne produit de notification, de relais mesh ou de
  ligne dans le fichier.
- **SC-002**: Un rattrapage de N SMS anciens produit exactement 1 événement récapitulatif,
  quel que soit N (≥ 1).
- **SC-003**: Avec la fenêtre à 0, le comportement est identique à celui d'avant la feature
  (tous les tests existants de la réception passent sans changement).
- **SC-004**: Un SMS de moins de 24 h rattrapé après une coupure déclenche tout, comme un SMS
  relevé en direct.

## Assumptions

- Les SMS rangés en silence ne sont **pas** écrits dans `inbox.file`, comme ce sera le cas pour
  l'import historique (#142) : le fichier reflète le direct ; la base reste la référence
  complète pour le reporting.
- La borne basse de 1 h évite qu'une coupure Bluetooth de quelques minutes rende des SMS
  silencieux ; la borne haute de 365 j couvre tous les usages sans recourir à 0.
- L'âge se mesure avec l'horloge du PC pour la prise en charge et la date fournie par le
  téléphone pour la réception ; un décalage d'horloge de quelques minutes est sans effet
  pratique face à une fenêtre d'au moins 1 h.
- Pas d'API, de `--dry-run` ni d'événement de retard : écartés dans #170 (usine à gaz).
- `bsms` n'a pas de webhooks : les consommateurs externes suivent le journal
  (`events --follow`) ou `inbox.file`, tous deux couverts par FR-002.
