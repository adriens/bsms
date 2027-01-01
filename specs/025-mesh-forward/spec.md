# Feature Specification: Transférer des SMS vers un réseau Meshtastic

**Feature Branch**: `025-mesh-forward`

**Created**: 2027-01-01

**Status**: Draft

**Input**: User description: issue #82. Un SMS reçu sur le téléphone relié à bsms est renvoyé sur un canal d'un réseau Meshtastic, **directement par bsms** (sans Python ni outil externe), pour être lu hors réseau mobile. On commence par le plus simple, un « Hello world from github.com/adriens/bsms » sur le canal public, puis on couvre les canaux privés.

## Contexte

- Le matériel visé est un nœud Meshtastic relié à bsms par **USB série** (nœud classique branché en USB-C sur le PC : Heltec, RAK, T-Echo…) ou par **TCP** (nœud simulé sur le PC, Cardputer Zero avec une extension LoRa qui fait tourner `meshtasticd`). Ce nœud porte la radio et la clé de chaque canal. En conditions réelles, les messages voyagent par radio LoRa : ni Wi-Fi ni Internet entre le nœud de bsms et celui du destinataire.
- Un nœud a jusqu'à 8 canaux : le canal principal (dit **public** ici) et jusqu'à 7 canaux **privés**, chacun avec un nom et une clé propres.
- Le téléphone relié à bsms est en pratique un second téléphone resté à la maison, dont le numéro est donné aux proches. En attendant ce second téléphone, tout se teste avec le téléphone actuel (seuls les SMS `mesh:` sont concernés, transfert actif). Passer au second téléphone ne demande que de l'appairer à la place, sans changement de bsms.

## Clarifications

### Session 2027-01-01

- Q: Combien de temps un message mesh peut-il attendre dans la file avant d'expirer ? → A: 6 h par défaut, réglable.
- Q: Quel écart minimal entre deux messages mesh successifs, morceaux `k/n` compris ? → A: 10 s par défaut, réglable.
- Q: Connexion permanente au nœud ou à la demande ? → A: À la demande (connexion, envoi, déconnexion). Quand la file n'est pas vide et le nœud injoignable, nouvelle vérification chaque minute. Un nœud TCP `meshtasticd` n'accepte qu'un client à la fois.
- Q: Numéro partagé par plusieurs contacts du carnet ? → A: Jamais transféré, refus journalisé « expéditeur ambigu », quels que soient les droits. Les doublons de numéro seront interdits dans le carnet par une feature séparée.
- Q: Gestion des droits dans `bsms console` ? → A: Hors de la 025 (CLI seulement) ; une vue console « Canaux » (grille canaux × contacts/groupes) fera l'objet d'une feature séparée (#85).
- Q: Le mesh dans l'API de `serve` ? → A: Lecture seule dans la 025 : état, canaux connus, droits, file mesh. Aucune écriture (envoi, droits) par l'API avant un mot de passe fort (024).

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Envoyer un message sur le mesh depuis bsms (Priority: P1)

L'utilisateur envoie un texte sur un canal Meshtastic avec `bsms mesh send`, comme il envoie un SMS avec `bsms send`, sur le canal public (`pub`) ou sur un canal privé désigné par son nom. C'est le socle du transfert et le premier test : `bsms mesh send --channel pub "Hello world from github.com/adriens/bsms"`.

**Why this priority**: c'est le plus petit morceau utile et testable. Il valide le lien avec le nœud, les canaux et le découpage des longs messages, que le transfert des SMS réutilise.

**Independent Test**: avec le nœud simulé, `bsms mesh send --channel pub "Hello world from github.com/adriens/bsms"` : le message apparaît sur le canal public dans l'appli Meshtastic connectée au même nœud, et aucun autre programme n'a été lancé par bsms.

**Acceptance Scenarios**:

1. **Given** un nœud joignable et configuré dans bsms, **When** `bsms mesh send --channel pub "Hello world from github.com/adriens/bsms"`, **Then** le message part sur le canal public et bsms affiche qu'il a été remis au nœud (livraison radio non garantie).
2. **Given** un canal privé nommé `famille` dans le nœud, **When** `bsms mesh send --channel famille "Bien arrivé"`, **Then** le message part sur ce canal seulement.
3. **Given** un nom de canal absent du nœud, **When** `bsms mesh send --channel inconnu "…"`, **Then** rien n'est envoyé, le code est 2 et le message liste les canaux disponibles.
4. **Given** ni `--channel` ni canal par défaut réglé, **When** `bsms mesh send "…"`, **Then** rien n'est envoyé, le code est 2 et le message dit d'indiquer `--channel` ; le canal public n'est jamais choisi implicitement.
5. **Given** un texte trop long pour un seul message mesh, **When** on l'envoie, **Then** il part en plusieurs messages numérotés (`1/3`, `2/3`, `3/3`) dans l'ordre, sans couper au milieu d'un caractère.
6. **Given** un texte lu sur l'entrée standard (`echo … | bsms mesh send -`), **When** on l'envoie, **Then** il part comme un texte passé en argument.
7. **Given** un nœud injoignable ou aucun nœud configuré, **When** `bsms mesh send …`, **Then** le code est 4 (ou 2 si non configuré) avec un message en français qui dit quoi vérifier ; rien n'est perdu silencieusement.
8. **Given** `--json`, **When** on envoie, **Then** la sortie est un objet JSON (canal, nombre de messages, résultat).
9. **Given** un nœud branché en USB et désigné par son port série, **When** `bsms mesh send --channel pub "…"`, **Then** le résultat est le même qu'en TCP. Si l'utilisateur n'a pas le droit d'ouvrir le port, le code est 4 et le message explique comment obtenir l'accès (groupe série).

---

### User Story 2 - Transférer les SMS reçus qui commencent par `mesh:` (Priority: P2)

Hors réseau, l'utilisateur active le transfert. Un proche autorisé écrit `mesh:famille Tu es bien arrivé ?` au numéro du téléphone de bsms : `bsms serve` reçoit le SMS, retire le préfixe et envoie `Maman : Tu es bien arrivé ?` sur le canal `famille`. Les autres SMS restent sur le téléphone.

**Why this priority**: c'est la cible du projet. Elle dépend de l'US1 pour l'envoi.

**Independent Test**: transfert actif, `Maman` autorisée sur `famille`. Un SMS fictif reçu de Maman « mesh:famille Tu es bien arrivé ? » apparaît sur le canal `famille` du nœud simulé. « Tu es bien arrivé ? » sans préfixe et « #JO2027 trop bien » ne partent pas.

**Acceptance Scenarios**:

1. **Given** le transfert actif et un contact autorisé sur le canal `famille`, **When** il envoie `mesh:famille Tu es bien arrivé ?`, **Then** `Maman : Tu es bien arrivé ?` part sur `famille`, préfixe retiré, expéditeur indiqué par son nom de contact.
2. **Given** le transfert actif, **When** un SMS ne commence pas par `mesh:` (y compris un hashtag `#…`), **Then** il n'est pas transféré.
3. **Given** le transfert inactif, **When** un SMS `mesh:famille …` arrive, **Then** il n'est pas transféré, ni plus tard à la réactivation.
4. **Given** un expéditeur qui n'est pas un contact, **When** il envoie `mesh:famille …`, **Then** rien n'est transféré et un événement d'avertissement est journalisé.
5. **Given** un contact non autorisé sur le canal visé, ou un canal absent du nœud, **When** il envoie `mesh:secret …`, **Then** rien n'est transféré et un événement d'avertissement dit pourquoi (canal inconnu ou non permis). Aucun SMS de réponse n'est envoyé à l'expéditeur.
6. **Given** un contact autorisé sur le public, **When** il envoie `mesh:pub Route coupée au col`, **Then** le message part sur le canal public. Un contact qui n'a pas ce droit ne peut jamais diffuser en public.
7. **Given** le nœud injoignable au moment de la réception, **When** le SMS doit être transféré, **Then** il attend dans la file mesh et part dès que le nœud revient, ou expire après le délai configuré, avec un événement dans les deux cas.

---

### User Story 3 - Activer, limiter et suivre le transfert (Priority: P2)

L'utilisateur active le transfert avant de partir (`bsms mesh on --until <date>`), le coupe au retour (`bsms mesh off`), consulte son état (`bsms mesh status`) et règle quels contacts ou groupes ont droit à quels canaux. Chaque transfert, refus ou échec se voit dans le journal, comme pour les SMS.

**Why this priority**: sans activation ni droits par contact, le transfert serait soit inutilisable, soit risqué.

**Independent Test**: `bsms mesh allow Maman famille`, puis `bsms mesh on --until` dans 1 minute : `mesh status` montre « actif jusqu'à … » et les droits ; après l'échéance, l'état repasse à inactif et un SMS `mesh:` n'est plus transféré.

**Acceptance Scenarios**:

1. **Given** le transfert inactif, **When** `bsms mesh on`, **Then** il est actif jusqu'à `bsms mesh off`, y compris après un redémarrage de `serve` ou du PC.
2. **Given** `bsms mesh on --until <date ou durée>`, **When** l'échéance passe, **Then** le transfert se désactive seul et un événement le signale.
3. **Given** un contact ou un groupe, **When** `bsms mesh allow <contact|groupe> <canal>…` ou `bsms mesh deny …`, **Then** ses canaux permis sont mis à jour. `pub` désigne le canal public. Un membre d'un groupe a les droits du groupe en plus des siens.
4. **Given** `bsms mesh status`, **When** on le lance, **Then** il affiche l'état (actif, jusqu'à quand), le nœud configuré et s'il répond, ses canaux, les droits par contact ou groupe et la file mesh (en attente, échecs).
5. **Given** un transfert, un refus, un dépassement ou un échec, **When** on consulte `bsms events`, l'API ou le tableau de bord, **Then** l'événement y figure avec sa cause (masquage respecté), et on le reconnaît immédiatement comme lié au mesh.
6. **Given** le débit horaire atteint, **When** d'autres messages arrivent, **Then** un seul avertissement « débit atteint » indique combien de messages attendent et l'heure de reprise. Un événement « reprise » suit quand ils repartent.

### Edge Cases

- `mesh:` sans nom de canal, ou `mesh:famille` sans texte : non transféré, avertissement journalisé.
- Casse et espaces : `MESH:Famille  texte` est reconnu (casse ignorée, espaces en tête du texte retirés). `mesh:` au milieu du SMS ne compte pas.
- SMS long (plusieurs segments) : découpé en messages mesh numérotés ; au-delà de 3 messages mesh (par défaut), le texte est tronqué avec la marque `… [tronqué, N car. restants]` et un avertissement est journalisé.
- Accents et emoji : conservés, y compris les emoji composés (👨‍👩‍👧) qui ne sont jamais coupés en deux. La limite de taille d'un message mesh se compte en octets UTF-8, pas en caractères ni en segments SMS.
- Nœud redémarré ou canaux renommés : les noms sont relus dans le nœud. Un nom qui a disparu devient « canal inconnu ».
- Plusieurs SMS à la suite : envoyés dans l'ordre d'arrivée, espacés pour respecter le temps d'antenne.
- Numéro partagé par plusieurs contacts : l'expéditeur est ambigu, le SMS n'est pas transféré (refus journalisé « expéditeur ambigu », sans SMS de réponse), même si l'un des contacts a le droit.
- Base de démo : aucune émission vers un vrai nœud, comme aucun vrai SMS n'est envoyé.
- Mode masqué : numéros masqués dans la sortie et les événements. Le message mesh lui-même porte le nom du contact, pas son numéro.
- Canal public : jamais utilisé par défaut. Il faut `--channel pub` pour `mesh send`, ou un droit explicite pour le transfert.
- Appli Meshtastic connectée en TCP au même nœud : l'envoi de bsms la déconnecte le temps de l'envoi, et elle se reconnecte ensuite. En USB série, l'appli peut rester connectée en Bluetooth au même nœud sans conflit.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: bsms MUST dialoguer directement avec le nœud Meshtastic, sans lancer de programme externe (Python ou autre) et sans dépendance système supplémentaire. Il reste un exécutable autonome.
- **FR-002**: Le nœud MUST être désigné par un seul réglage, au choix : un port série USB (ex. `/dev/ttyACM0`) ou une adresse réseau (port Meshtastic 4403 par défaut). Les deux liens transportent le même protocole Meshtastic, et toutes les fonctions mesh marchent à l'identique sur l'un ou l'autre. Sans réglage, les commandes mesh le disent et indiquent comment le régler. Un port série inaccessible (droits du groupe série, appareil absent ou déjà ouvert) est signalé avec la cause et la correction à faire.
- **FR-002b**: bsms MUST se connecter au nœud seulement le temps d'un envoi (ou de la lecture des canaux pour `status`), puis libérer le lien, pour ne pas en priver l'appli Meshtastic. Un nœud TCP n'accepte qu'un seul client à la fois, et un port série n'est ouvert que par un seul programme. Quand la file n'est pas vide et le nœud injoignable, bsms réessaie chaque minute. « Nœud perdu » est journalisé au premier échec et « nœud retrouvé » au premier succès qui suit.
- **FR-003**: `bsms mesh send [--channel <nom>] <texte|->` MUST envoyer le texte sur le canal nommé (`pub` pour le public). Sans `--channel`, le canal par défaut réglé (`mesh.channel`) est utilisé ; sans ce réglage, `--channel` est obligatoire (code 2). Le public n'est jamais choisi implicitement. Un nom inconnu est refusé (code 2) avec la liste des canaux du nœud.
- **FR-004**: Les noms de canaux MUST être ceux du nœud, comparés sans tenir compte de la casse. `pub` désigne toujours le canal public.
- **FR-005**: Un texte dépassant la taille d'un message mesh MUST être découpé en messages numérotés `k/n`, envoyés dans l'ordre. La taille se compte en octets UTF-8, numérotation et nom de l'expéditeur compris ; le nom ne figure que sur le premier message. La coupe se fait de préférence entre deux mots, jamais au milieu d'un caractère ni d'un emoji composé. Au-delà d'un maximum de messages par texte (3 par défaut, réglable de 1 à 8), le texte MUST être tronqué : le dernier message se termine par une marque visible qui indique combien de caractères manquent.
- **FR-005b**: `bsms mesh send --dry-run` MUST afficher, sans rien émettre, le canal, la taille en octets et le découpage prévu.
- **FR-006**: Le résultat affiché MUST distinguer « remis au nœud » d'un échec, en rappelant que la réception radio n'est pas garantie.
- **FR-007**: `serve` MUST transférer un SMS reçu si et seulement si le transfert est actif, le SMS commence par `mesh:<canal>`, l'expéditeur est un contact (ou membre d'un groupe) autorisé sur ce canal, et le canal existe dans le nœud. Un numéro porté par plusieurs contacts n'est jamais transféré.
- **FR-008**: Le message transféré MUST être `<nom de l'expéditeur> : <texte sans le préfixe>`.
- **FR-009**: Un SMS `mesh:` non transféré (expéditeur inconnu, canal inconnu ou non permis, texte vide, transfert inactif) MUST produire un événement d'avertissement avec la cause. Aucun SMS de réponse n'est envoyé.
- **FR-010**: Les messages à transférer MUST passer par une file mesh durable : ordre d'arrivée, au moins 10 s entre deux messages mesh, morceaux `k/n` compris (réglable), au plus 20 messages mesh par heure par défaut (réglable ; au-delà, les messages attendent dans la file), nouvelles tentatives si le nœud est injoignable, expiration 6 h après la mise en file (réglable), et aucune perte au redémarrage.
- **FR-011**: `bsms mesh on [--until <date|durée>]`, `bsms mesh off` et `bsms mesh status` MUST gérer et montrer l'état du transfert. L'état persiste aux redémarrages et l'échéance le désactive seule.
- **FR-012**: `bsms mesh allow|deny <contact|groupe> <canal>…` MUST gérer les canaux permis, et `bsms mesh rights` MUST lister qui a droit à quels canaux, en indiquant si le droit est direct ou hérité d'un groupe. Les droits ne visent que des contacts ou des groupes existants, jamais un numéro brut. Un membre d'un groupe hérite des droits du groupe. Supprimer un contact, ou le retirer d'un groupe, retire les droits correspondants. Aucun droit par défaut, et le canal public n'est jamais permis implicitement. `bsms mesh send` en ligne de commande n'a pas besoin de droit : l'accès local à bsms vaut autorisation, comme pour `bsms send`, mais le canal public y reste explicite (`--channel pub`). `bsms mesh on` et `bsms mesh status` MUST avertir quand aucun droit n'est configuré, puisqu'aucun SMS ne serait transféré.
- **FR-013**: Chaque envoi, transfert, refus, nouvelle tentative, expiration et changement d'état MUST être un événement du journal, visible dans `bsms events`, l'API et le tableau de bord, avec les niveaux et le masquage existants. Ces événements forment une famille reconnaissable (nom préfixé `mesh_`, libellé français commençant par « mesh », symbole propre), filtrable d'un seul critère. Ils portent le canal et l'origine (commande `send` ou SMS reçu #id). Catalogue minimal : activé ou désactivé (avec la cause « échéance »), mis en file, remis au nœud (`k/n`), tronqué (caractères coupés), débit horaire atteint (messages en attente et heure de reprise, une seule fois par blocage), reprise, non transféré (cause), nœud perdu ou retrouvé, expiré, droits changés. Dépassements et refus sont au niveau avertissement.
- **FR-014**: Les commandes mesh MUST accepter `--json` et suivre les codes de sortie de bsms : 0 succès, 1 échec, 2 usage ou réglage, 3 résultat inconnu, 4 message encore en attente dans la file mesh (nœud injoignable, débit ou espacement).
- **FR-015**: En démo, aucune commande ni transfert ne MUST émettre vers un nœud réel.
- **FR-016**: bsms MUST ne jamais lire, stocker ni afficher les clés des canaux : elles restent dans le nœud.
- **FR-017**: L'API de `bsms serve` MUST exposer en lecture seule, avec la même authentification que les autres routes, l'état du transfert, les canaux connus du nœud (sans clé), les droits (directs ou hérités) et la file mesh (sans le texte des messages). Ces routes lisent la base et ne se connectent jamais au nœud. Aucune route ne modifie le transfert, les droits ni n'envoie sur le mesh.

### Key Entities

- **Nœud** : l'appareil Meshtastic relié à bsms par USB série ou TCP. Il porte la radio, la liste des canaux (numéro, nom, public ou privé) et leurs clés.
- **Canal** : destination d'un message mesh. `pub` est le canal public ; les autres sont désignés par leur nom.
- **Droit mesh** : un contact ou un groupe (jamais un numéro brut), et la liste des canaux sur lesquels ses SMS `mesh:` peuvent être transférés. Un contact cumule ses droits directs et ceux de ses groupes.
- **État du transfert** : actif ou inactif, échéance éventuelle.
- **Message mesh** : un texte à envoyer (canal, origine `send` ou SMS reçu, découpage, état : en attente, remis, échoué, expiré) dans la file mesh.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: « Hello world from github.com/adriens/bsms » envoyé par `bsms mesh send --channel pub` apparaît dans l'appli Meshtastic connectée au nœud en moins de 10 secondes.
- **SC-002**: Un SMS `mesh:<canal> …` d'un contact autorisé apparaît sur le bon canal au plus tard 2 minutes après son arrivée sur le téléphone, transfert actif et nœud joignable.
- **SC-003**: Sur un jeu de SMS de test (sans préfixe, hashtags, `mesh:` au milieu, expéditeurs inconnus, canaux non permis), 0 SMS est transféré à tort.
- **SC-004**: Aucun message mesh n'est perdu lors d'un redémarrage de `serve` ou d'une coupure du nœud de moins que le délai d'expiration.
- **SC-005**: Pendant tout le fonctionnement, bsms ne lance aucun programme externe.
- **SC-006**: Un texte de 600 caractères arrive complet, en messages numérotés dans l'ordre.

## Assumptions

- Deux liens sont pris en charge, avec le même protocole Meshtastic (trames ToRadio/FromRadio) :
  - **USB série**, le cas recommandé en production : un nœud classique branché en USB-C sur le PC de bsms, alimenté par le câble, sans réseau ni port ouvert. L'utilisateur doit avoir accès au port série (groupe `dialout` ou `uucp` selon la distribution).
  - **TCP** (port 4403 par défaut) : le nœud simulé du banc de test (#82) et le Cardputer Zero. `meshtasticd` ne se pilote qu'en TCP, et le port USB-C du Cardputer ne fournit pas de port série Meshtastic.

  Le Bluetooth et le MQTT sont hors périmètre pour bsms : le MQTT ne sert qu'au banc de test.
- La liaison TCP avec le nœud n'a pas d'authentification côté Meshtastic : qui atteint le port peut piloter le nœud. Le nœud doit être joignable uniquement en local (bsms sur la même machine) ou sur un réseau de confiance filtré. La documentation le dit, et `bsms mesh status` signale une adresse qui n'est pas locale. Le lien USB série n'a pas ce risque.
- Une piste est de faire tourner bsms directement sur le Cardputer Zero (Linux ARM 64 bits), avec un TCP local. Elle n'est pas validée : il faut vérifier que sa puce Bluetooth gère le lien avec le téléphone (MAP).
- Les canaux privés sont protégés par leur clé (PSK), configurée et partagée avec l'appli Meshtastic (QR code ou URL de canal). bsms n'a ni authentification ni clé à gérer.
- Le numéro d'un expéditeur de SMS peut être usurpé : les droits mesh limitent les abus mais ne constituent pas une authentification forte. C'est accepté pour un usage familial ou associatif. Les messages transférés restent signés du nom du contact et journalisés.
- Le nœud est déjà configuré avec l'appli ou le client Meshtastic : région légale, canaux, clés. bsms ne modifie pas sa configuration.
- Sur un canal, un message est diffusé sans accusé de réception radio. « Remis au nœud » est le meilleur résultat observable, comme « accepté par le téléphone » pour les SMS.
- Taille maximale d'un message mesh : 233 octets (vérifié : 234 est refusé). Elle se compte en octets UTF-8, donc un caractère accentué en vaut 2, « € » 3 et un emoji 4. Le nombre de segments SMS ne la prédit pas : 160 « é » tiennent en 1 SMS (GSM-7) mais font 320 octets, soit 2 messages mesh. À l'inverse, une phrase française de 143 caractères coûte 3 SMS (UCS-2) et tient en 1 message mesh. Les SMS reçus arrivent recollés et peuvent dépasser 3 segments. Avec le préréglage par défaut (LongFast), un message plein occupe la radio environ 2,2 s, et plus encore avec les relais. D'où un plafond de 3 messages par texte (environ 650 octets, comme un SMS de 3 segments) et un garde-fou de 20 messages mesh par heure. Ces deux valeurs sont réglables, comme l'expiration (6 h par défaut) et l'espacement (10 s par défaut).
- Seuls les SMS reçus après l'activation sont transférés. Pas de rattrapage des SMS reçus pendant que le transfert était inactif.
- Un SMS `mesh:` non transféré reste un SMS reçu normal, visible dans la boîte de réception de bsms.
- Hors périmètre : messages directs à un nœud, sens retour mesh → SMS, alertes bsms sur le mesh, configuration du nœud par bsms, gestion des droits dans `bsms console` (#85).
- Une bibliothèque de décodage du protocole du nœud pourra être nécessaire ; son ajout sera justifié au plan (principe de dépendances minimales).
