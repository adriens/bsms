# Feature Specification: État réseau du téléphone

**Feature Branch**: `019-phone-network`

**Created**: 2027-01-01

**Status**: Draft

**Input**: User description: "Issue #62 : réseau du téléphone (service, niveau de signal, opérateur, itinérance) et batterie, relevés régulièrement et consignés comme événements afin d'être observables et affichables dans bsms about. Seules les données utiles sont gardées. bsms reste agnostique : identique sous KDE, GNOME, XFCE… ou sans bureau."

## Contexte

`bsms about` affiche la batterie du téléphone, mais rien sur le réseau mobile. Or un SMS ne
part pas sans réseau : savoir que le téléphone n'a pas de service, capte mal ou est en itinérance
explique un envoi en échec ou une relève vide. Ces informations ne sont pas fournies par la pile
Bluetooth habituelle ; le téléphone les transmet par son profil mains-libres, que le poste peut
lire sans jamais prendre en charge un appel ni son audio (essai du 2027-01-01, voir #62).

## Clarifications

### Session 2027-01-01

- Q: Mode de relevé ? → A: connexion brève à chaque relevé (toutes les 5 min par défaut), lecture
  puis déconnexion ; jamais de connexion mains-libres maintenue.
- Q: Profil mains-libres réservé par le service audio ? → A: `bsms setup` propose de le libérer,
  après confirmation (configuration utilisateur, sans sudo) ; sinon, seulement la consigne.
- Q: Exemple final de `setup` ? → A: le numéro du téléphone émetteur : réglage `phone.number`,
  sinon celui que donne le téléphone, sinon `setup` le demande (facultatif) et l'enregistre ;
  à défaut, l'exemple fictif. Affiché seulement dans `setup` et `config`, jamais dans `about`.
- Q: Indicatif du pays (`country`) non réglé ? → A: `setup` le propose, d'après le réseau du
  téléphone (MCC, hors itinérance), sinon d'après le fuseau horaire ; une touche le garde.
- Q: Numéro dans `bsms about` ? → A: oui (revient sur le choix précédent) : indicatif, pays
  ISO 3166-1 alpha-3 et numéro au format de son pays, toujours masqué après ses 2 premiers
  chiffres (`+687 · NCL · +687 00.••.••`) ; `--mask` ne garde que l'indicatif et le pays.
- Q: Réponses [o/N] et [O/n] ? → A: une seule touche, sans Entrée, dans un terminal (comme
  oh-my-zsh) ; les confirmations d'effacement, d'envoi à un groupe et de code d'appairage
  gardent la saisie suivie d'Entrée.
- Q: Adresse Bluetooth dans `setup` ? → A: fin toujours masquée (`AA:BB:CC:••:••:••`), sauf
  dans la ligne `export BSMS_DEVICE=…` à copier ; `devices` et `check` inchangés.
- Q: Téléphone hors de portée puis de retour ? → A: `serve` redemande la connexion Bluetooth
  (30 s, puis jusqu'à 5 min, sans limite), consigne les échecs (`connect_failed`) et le retour
  (`phone_back`, puis `network_state` même si l'état n'a pas changé) ; ce qui attendait (file,
  relève, relevé du réseau) est traité aussitôt. Réglage `phone.reconnect`, true par défaut.
- Q: Date dans la sortie de `serve` et `bsms events` ? → A: date et heure ISO sur chaque ligne
  (`2027-01-01 17:39:41`).
- Q: `setup` pendant un relevé de `serve` ? → A: un seul relevé à la fois, tous processus confondus
  (verrou) ; le fichier `51-bsms-reseau.conf` n'est pas une configuration personnelle.
- Q: Réponse par défaut de « Libérer le profil mains-libres ? » → A: oui, `[O/n]` (sans risque,
  réversible) ; les questions destructives et le code d'appairage restent `[o/N]`.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Le réseau du téléphone consigné dans le journal (Priority: P1)

Avec `bsms serve` lancé, l'utilisateur retrouve dans le journal d'événements (`bsms events`,
`GET /events`, console, tableau de bord) chaque changement notable de l'état du téléphone :
service mobile perdu ou retrouvé, niveau de signal, opérateur, passage en itinérance, batterie.
Il peut ainsi relier un envoi en échec à une perte de réseau, ou être alerté quand le téléphone
s'épuise.

**Why this priority**: c'est la source unique des autres usages (affichage, API, alerte) ; sans
elle, rien n'est observable.

**Independent Test**: avec un téléphone simulé dont le réseau varie, lancer `serve`, faire
passer le service de présent à absent puis présent : le journal contient exactement les
changements, sans doublon ni donnée personnelle.

**Acceptance Scenarios**:

1. **Given** `serve` lancé et le téléphone joignable, **When** le premier relevé réussit,
   **Then** un événement donne l'état complet : service, signal (0 à 5), itinérance, opérateur,
   batterie.
2. **Given** un état déjà consigné, **When** un relevé donne le même état, **Then** aucun
   événement n'est ajouté.
3. **Given** le service présent, **When** le téléphone perd le réseau, **Then** un événement
   d'avertissement « réseau perdu » est consigné ; au retour, « réseau retrouvé ».
4. **Given** la batterie au-dessus du seuil bas, **When** elle passe sous ce seuil, **Then** un
   événement d'avertissement est consigné, une seule fois jusqu'à ce qu'elle remonte.
5. **Given** le téléphone injoignable, **When** un relevé échoue, **Then** aucun état n'est
   inventé et le relevé suivant réessaie, sans remplir le journal d'échecs identiques.

---

### User Story 2 - `bsms about` affiche le réseau (Priority: P1)

L'utilisateur lance `bsms about` et voit une ligne « réseau » : opérateur, barres de signal,
itinérance éventuelle, et l'âge du relevé (« il y a 2 min »). La ligne téléphone garde sa jauge
de batterie. La sortie reste rapide, locale et partageable.

**Why this priority**: c'est la demande d'origine (#62) et l'usage le plus visible.

**Independent Test**: avec un état réseau consigné dans la base, `bsms about` affiche la ligne
réseau sans contacter le téléphone ; `--json` contient les mêmes données.

**Acceptance Scenarios**:

1. **Given** un état réseau consigné il y a 2 minutes, **When** `bsms about`, **Then** la ligne
   réseau montre opérateur, barres de signal et « il y a 2 min », en moins d'une seconde.
2. **Given** le téléphone en itinérance, **When** `bsms about`, **Then** l'itinérance est
   signalée sur la ligne réseau.
3. **Given** aucun état consigné (serve jamais lancé), **When** `bsms about`, **Then** la ligne
   réseau donne un conseil (lancer `bsms serve`) au lieu d'une valeur.
4. **Given** un état plus ancien que la durée de validité, **When** `bsms about`, **Then** la
   valeur est présentée comme ancienne (âge visible), jamais comme actuelle.
5. **Given** `--mask`, **When** `bsms about`, **Then** l'opérateur reste visible (ce n'est pas
   une donnée personnelle) ; le téléphone reste masqué comme aujourd'hui.

---

### User Story 3 - Relevé impossible, explication claire (Priority: P2)

Sur beaucoup de postes, le service audio du bureau réserve déjà le profil mains-libres : le
relevé est alors impossible. L'utilisateur le comprend (`bsms about`, journal de `serve`) et
sait quoi faire, quel que soit son bureau ou sans bureau ; bsms ne modifie jamais lui-même la
configuration audio.

**Why this priority**: c'est le cas par défaut le plus fréquent ; sans explication, la
fonctionnalité semble cassée.

**Independent Test**: profil mains-libres déjà réservé par un autre programme : `serve`
consigne une seule fois la raison ; `bsms about` affiche « réseau indisponible » et la consigne.

**Acceptance Scenarios**:

1. **Given** le profil réservé par un autre programme, **When** `serve` démarre, **Then** un
   seul événement d'avertissement explique la cause ; les envois et la relève des SMS continuent
   normalement.
2. **Given** ce cas, **When** `bsms about`, **Then** la ligne réseau dit « indisponible » avec la
   consigne pour libérer le profil (dont `bsms setup`).
4. **Given** le profil réservé par le service audio, **When** `bsms setup` dans un terminal,
   **Then** il explique l'effet (le poste ne sert plus de kit mains-libres pour les appels ; le
   téléphone se déconnecte quelques secondes), demande confirmation [o/N], et seulement si
   « o » : écrit la configuration utilisateur, relance le service audio, reconnecte le
   téléphone et vérifie qu'un relevé réussit.
5. **Given** la même situation hors terminal, ou une réponse autre que « o », **When**
   `bsms setup`, **Then** rien n'est modifié ; le réseau est signalé comme avertissement, qui
   ne rend pas l'installation incomplète.
3. **Given** le profil libéré ensuite, **When** le relevé suivant a lieu, **Then** l'état réseau
   est consigné sans redémarrer `serve`.

---

### User Story 4 - `bsms about` affiche la pile audio (Priority: P3)

Comme pour obexd et D-Bus, `bsms about` montre une ligne « audio » : serveur audio et
gestionnaire de session avec leur version (ex. « PipeWire 1.6.2 · WirePlumber 0.5.13 »), et si
le profil mains-libres est libre pour bsms. C'est l'information à partager quand le réseau est
indisponible.

**Why this priority**: aide au diagnostic de US3 ; non bloquant pour le relevé.

**Independent Test**: avec des processus audio simulés, `bsms about` affiche leur nom et leur
version ; sans serveur audio, « aucun serveur audio ».

**Acceptance Scenarios**:

1. **Given** PipeWire et WirePlumber lancés, **When** `bsms about`, **Then** la ligne audio
   donne leurs noms et versions ; `--json` les expose.
2. **Given** PulseAudio à la place, **When** `bsms about`, **Then** la ligne audio donne
   PulseAudio et sa version.
3. **Given** aucun serveur audio (serveur sans son, session SSH), **When** `bsms about`,
   **Then** la ligne audio dit « aucun serveur audio », sans erreur.
4. **Given** un état de relevé connu, **When** `bsms about`, **Then** la ligne audio précise
   « mains-libres libre » ou « mains-libres réservé », d'après le dernier relevé.

---

### Edge Cases

- Appel en cours ou entrant : bsms ne décroche, ne refuse ni ne prend jamais l'audio ; le son
  reste sur le téléphone. L'état d'appel, transmis par le téléphone avec les autres indicateurs,
  sert seulement à abandonner le relevé ; il n'est jamais conservé, affiché ni consigné.
- Téléphone sans carte SIM ou en mode avion : service absent, opérateur vide ; consigné comme
  « pas de réseau », sans erreur.
- Opérateur inconnu ou nom vide : la ligne réseau l'omet, le reste s'affiche.
- Signal qui oscille d'une barre en permanence : le journal n'est pas inondé (voir FR-006).
- Plusieurs téléphones appairés : seul le téléphone retenu par `serve` est relevé.
- Téléphone déconnecté entre deux usages (aucun autre profil ne tient la liaison) : le relevé
  le connecte le temps de la lecture, comme l'envoi d'un SMS, sans le garder connecté.
- Mode démo : un état réseau fictif et stable est fourni, aucun téléphone réel n'est contacté.
- Téléphone qui refuse la connexion mains-libres (réglage du téléphone) : traité comme relevé
  impossible, avec une consigne propre à ce cas.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: Pendant que `bsms serve` tourne, bsms MUST relever périodiquement l'état du
  téléphone retenu par une connexion brève (lecture puis déconnexion immédiate), toutes les
  5 minutes par défaut (réglable) ; bsms MUST NOT maintenir une connexion mains-libres ouverte
  entre deux relevés.
- **FR-002**: Seules ces données MUST être lues et conservées : service mobile (présent/absent),
  signal (0 à 5), itinérance (oui/non), nom de l'opérateur, batterie. L'état d'appel, les numéros,
  le nom du téléphone et toute autre indication MUST être ignorés.
- **FR-003**: bsms MUST NOT décrocher, refuser, passer ni router un appel, ni accepter de flux
  audio ; le relevé MUST NOT modifier le comportement du téléphone pendant un appel.
- **FR-003b**: Un relevé MUST NOT déconnecter le téléphone ni interrompre les autres usages
  Bluetooth en cours (audio multimédia, accès aux messages, autres profils) : seul le canal
  ouvert pour le relevé est refermé. Seule la libération du profil par `bsms setup` (FR-011b)
  peut déconnecter brièvement le téléphone, après l'avoir annoncé.
- **FR-004**: Le premier relevé réussi après le démarrage de `serve` MUST produire un événement
  donnant l'état complet.
- **FR-005**: Ensuite, un événement MUST être consigné seulement quand l'état change : service
  perdu (avertissement), service retrouvé, changement d'opérateur, entrée ou sortie
  d'itinérance, batterie sous le seuil bas (avertissement, une fois jusqu'à remontée).
- **FR-006**: Une variation du signal MUST être consignée seulement si elle dure, et au plus
  une fois par période de relevé, afin de ne pas inonder le journal.
- **FR-007**: Les nouveaux événements MUST suivre les règles du journal existant : même table,
  numéro d'ordre, origine `serve`, niveau, libellé français, aucune donnée personnelle, visibles
  dans `bsms events`, `GET /events`, la console et le tableau de bord ; `bsms events --help` les
  liste.
- **FR-008**: Un relevé impossible MUST être consigné une seule fois par cause tant qu'elle
  dure, et MUST NOT gêner l'envoi ni la relève des SMS.
- **FR-009**: `bsms about` MUST afficher une ligne « réseau » à partir du dernier état consigné
  (opérateur, barres de signal, itinérance, âge du relevé), sans contacter le téléphone et dans
  son délai actuel (moins d'une seconde) ; `--json` MUST exposer les mêmes données.
- **FR-010**: Un état plus vieux que 3 périodes de relevé MUST être présenté comme ancien (âge
  visible) ; sans état, la ligne réseau MUST donner un conseil.
- **FR-011**: Quand le profil mains-libres est réservé par un autre programme, bsms MUST
  l'expliquer (journal de `serve` et `bsms about`) avec une consigne valable quel que soit le
  bureau ; bsms MUST NOT modifier ni redémarrer un service audio sans confirmation explicite.
- **FR-011b**: `bsms setup` MUST, dans un terminal et quand le profil est réservé par un service
  audio qu'il sait configurer, proposer de le libérer après avoir expliqué l'effet ; sur « o »,
  il écrit uniquement une configuration utilisateur (sans sudo, réversible en supprimant un
  fichier indiqué), relance le service audio, reconnecte le téléphone et vérifie un relevé.
  Sinon (refus, hors terminal, service audio inconnu), il n'affiche que la consigne. Le réseau
  est une condition facultative : son absence est un avertissement, jamais un échec de
  l'installation.
- **FR-012**: Le comportement MUST être identique sous tout bureau (KDE, GNOME, XFCE…) ou sans
  bureau.
- **FR-013**: Le mode démo MUST fournir un état réseau fictif ; aucune donnée réelle n'y est
  lue.
- **FR-015**: `bsms about` MUST afficher une ligne « audio » : serveur audio (PipeWire,
  PulseAudio…) et gestionnaire de session (WirePlumber…) en cours, avec leur version, lus
  localement dans son délai actuel ; « aucun serveur audio » sinon ; `--json` MUST exposer les
  mêmes données. D'après le dernier relevé, elle MUST préciser si le profil mains-libres est
  libre ou réservé.
- **FR-016**: L'exemple final de `bsms setup` MUST utiliser le numéro du téléphone émetteur :
  réglage `phone.number`, sinon le numéro donné par le téléphone (`AT+CNUM`). Si aucun n'est
  connu, `setup` MUST, dans un terminal et hors `--json`, le demander (facultatif) et
  l'enregistrer dans `phone.number`, normalisé comme un numéro de contact. Ce numéro MUST NOT
  apparaître dans le journal, l'API, `about` ni `--json` de `setup` ; `--mask` garde l'exemple
  fictif et masque `config get`.
- **FR-019**: Si le réglage `country` n'est pas défini, `bsms setup` MUST, dans un terminal et
  hors `--json`, proposer un indicatif : celui du réseau du téléphone (MCC lu par
  `AT+COPS=3,2`, hors itinérance), sinon celui du fuseau horaire du poste. [O/n] l'enregistre ;
  « n » permet d'en saisir un autre ou de passer. Sans indicatif deviné, rien n'est demandé. Le
  MCC MUST NOT entrer dans l'état réseau, le journal ni `--json`.
- **FR-020**: `bsms about` MUST afficher une ligne `numéro` : indicatif, pays ISO 3166-1 alpha-3
  et numéro du téléphone (`phone.number`) au format international de son pays (libphonenumber),
  chiffres masqués après les 2 premiers suivant l'indicatif. Sans numéro valide, l'indicatif
  vient de `country` et le pays d'un indicatif partagé du fuseau horaire, sinon du pays principal.
  Le numéro MUST NOT apparaître en clair, ni en texte ni en `--json` ; `--mask` le retire.
- **FR-021**: Tant que `bsms serve` tourne, un téléphone déconnecté MUST être reconnecté
  (`Device1.Connect`) après 30 s puis à intervalle doublé jusqu'à 5 min, sans limite de durée,
  chaque échec consigné `connect_failed` (une seule fois si la file le consigne déjà) ; le retour
  MUST consigner `phone_back` puis relancer aussitôt la file, la relève et le relevé du réseau,
  dont le premier relevé réussi après `network_unavailable` consigne `network_state`.
  `phone.reconnect false` l'arrête.
- **FR-022**: La sortie humaine de `serve` et de `bsms events` MUST dater chaque ligne au format
  ISO (`AAAA-MM-JJ HH:MM:SS`, heure locale).
- **FR-023**: Deux processus bsms MUST NOT lire le réseau en même temps (verrou `network.lock`,
  attente bornée par le délai du relevé) ; la détection d'une configuration WirePlumber
  personnelle MUST ignorer le fichier écrit par bsms. « Libérer le profil mains-libres ? » est
  `[O/n]`.
- **FR-017**: Dans un terminal, les questions oui/non de `setup` et des assistants MUST accepter
  une seule touche (o, y, n, Entrée = réponse par défaut) sans Entrée ; Ctrl+C abandonne ; hors
  terminal, une ligne est lue.
- **FR-018**: La sortie humaine de `bsms setup` MUST masquer la fin des adresses Bluetooth,
  sauf dans la commande `export BSMS_DEVICE=…` à copier.
- **FR-014**: Le README MUST documenter la ligne réseau, les nouveaux événements, le cas du
  profil réservé (libération par `bsms setup` et retour arrière) et la garantie sur les appels.

### Key Entities

- **État réseau du téléphone** : service (présent/absent), signal (0-5), itinérance,
  opérateur, batterie (%), instant du relevé. Aucun identifiant personnel.
- **Événement d'état** : entrée du journal existant (état initial, réseau perdu/retrouvé,
  opérateur changé, itinérance, signal, batterie faible, relevé impossible), portant l'état utile
  sans donnée personnelle.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Une perte de réseau apparaît dans le journal au plus tard une période de relevé
  après qu'elle s'est produite.
- **SC-002**: Sur 24 h de fonctionnement avec un signal normal, le journal reçoit au plus
  quelques dizaines d'événements d'état, pas un par relevé.
- **SC-003**: `bsms about` reste sous une seconde avec les lignes réseau et audio.
- **SC-004**: Pendant un appel passé ou reçu avec `serve` lancé, l'audio reste sur le téléphone
  dans 100 % des essais.
- **SC-004b**: Sur 24 h de relevés, le téléphone n'est jamais déconnecté par bsms, et une
  musique lue du téléphone vers le poste n'est jamais interrompue par un relevé.
- **SC-005**: Aucune sortie (texte, JSON, journal, API) ne contient de numéro, nom de téléphone,
  adresse Bluetooth ou état d'appel.
- **SC-006**: Résultat identique sous KDE, un autre bureau et une session SSH sans bureau.

## Assumptions

- Le téléphone est déjà appairé et utilisable par bsms (018) ; seule l'exposition du réseau est
  ajoutée.
- L'utilisateur n'utilise pas le poste comme kit mains-libres pour ses appels (confirmé) ;
  libérer le profil mains-libres ne lui coûte donc rien.
- Période de relevé par défaut : 5 minutes, réglable ; seuil de batterie basse : 20 %, réglable.
- La batterie lue par le profil mains-libres a une précision de 20 %, comme aujourd'hui ; la
  batterie déjà fournie par BlueZ reste la source préférée quand elle existe.
- `bsms about` et les autres commandes ne relèvent pas l'état eux-mêmes : seul `serve` le fait,
  les autres lisent le journal.
- Les événements d'état suivent la conservation existante du journal.
- Hors périmètre : historique graphique du signal, métriques Prometheus dédiées (possible
  ensuite), modification de la configuration audio hors `bsms setup` et sans confirmation,
  demande d'évolution à PipeWire.
