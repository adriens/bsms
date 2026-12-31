# Feature Specification: Mode démo `bsms demo` (simulation sans aucun envoi)

**Feature Branch**: `011-demo-mode`

**Created**: 2027-01-01

**Status**: Draft

**Input**: User description: "j'aimerais avoir un système de simulation dryrun pour simuler des
envois divers et variés afin de voir vivre les files, dashboard avec de la donnée vivante mais
sans jamais envoyer de sms." Choix retenu (D) : une commande unique `bsms demo` qui combine un
téléphone simulé, un historique fictif et un générateur de trafic, et qui sert l'accueil, le
tableau de bord et l'API comme `bsms serve`.

## Clarifications

### Session 2027-01-01

- Q: La base de démo est-elle conservée entre deux lancements ? → A: Oui, base permanente dédiée, réutilisée et complétée ; une option de remise à zéro repart d'une base neuve.
- Q: Comment voir la démo dans la console terminal ? → A: `bsms demo --console` ouvre la console dans le même processus, simulation en fond et pages web toujours servies ; `bsms console --demo` ouvre aussi la console sur la base de démo depuis un autre terminal.
- Q: Quel carnet fictif pour la démo ? → A: une trentaine de contacts à fiche complète (identifiant client CRM-0001…, e-mail @example.nc, organisation…) dont quelques-uns ont refusé les SMS ; le générateur les vise parfois pour montrer les refus.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Voir le tableau de bord vivre en une commande (Priority: P1)

L'utilisateur lance `bsms demo`, sans téléphone ni Bluetooth. La commande affiche un bandeau
« SIMULATION », l'adresse de l'accueil et du tableau de bord, et les identifiants à utiliser.
Dans le navigateur, le tableau de bord montre déjà sept jours d'historique fictif (barres,
chiffres clés, écarts), puis de nouveaux SMS fictifs arrivent en continu : la file se remplit,
se vide, des SMS passent « envoyés », d'autres sont rejetés ou finissent en DLQ. Aucun SMS ne
part jamais.

**Why this priority**: c'est la demande : voir l'outil vivre avec des données réalistes, pour
une démonstration, une capture d'écran ou pour tester le tableau de bord.

**Independent Test**: sur une machine sans Bluetooth, lancer `bsms demo`, ouvrir l'adresse
affichée avec les identifiants affichés : l'historique est visible, et les chiffres changent
seuls dans la minute.

**Acceptance Scenarios**:

1. **Given** aucune démo en cours, **When** l'utilisateur lance `bsms demo`, **Then** la commande
   affiche « SIMULATION : aucun SMS ne sera envoyé », l'adresse de l'accueil, celle du tableau de
   bord et les identifiants, puis continue de tourner jusqu'à Ctrl+C.
2. **Given** la démo lancée, **When** l'utilisateur ouvre le tableau de bord, **Then** les barres
   des 24 dernières heures et des 7 derniers jours ne sont pas vides et les cartes montrent un
   écart avec la période précédente.
3. **Given** la démo ouverte depuis une minute, **When** l'utilisateur regarde le tableau de bord,
   **Then** de nouveaux SMS sont apparus dans le fil d'activité et la file a changé.
4. **Given** la démo lancée, **When** l'utilisateur ouvre l'accueil, le tableau de bord ou le
   résumé JSON, **Then** chacun indique clairement qu'il s'agit d'une simulation.
5. **Given** la démo en cours, **When** l'utilisateur appuie sur Ctrl+C, **Then** elle s'arrête
   proprement, comme `serve`, avec le code de sortie 0.

---

### User Story 2 - Voir tous les cas, y compris les problèmes (Priority: P1)

Le téléphone simulé se comporte comme un vrai : il accepte la plupart des SMS après un délai
réaliste, en rejette certains, donne parfois un résultat inconnu, et devient de temps en temps
injoignable pendant un moment. L'utilisateur voit ainsi tous les états du service (envoi actif,
pause, téléphone injoignable avec le délai avant nouvel essai) et tous les états des SMS
(en attente, en cours, envoyé, rejeté, inconnu, expiré, DLQ).

**Why this priority**: une démonstration où tout réussit ne montre ni la DLQ ni les reprises,
qui sont justement la valeur de la file.

**Independent Test**: laisser tourner la démo 5 minutes : chaque état de SMS et chaque état du
service est apparu au moins une fois.

**Acceptance Scenarios**:

1. **Given** la démo en cours, **When** le téléphone simulé devient injoignable, **Then** le
   tableau de bord affiche « téléphone injoignable » avec le délai avant le prochain essai, et
   les SMS restent en file sans être perdus.
2. **Given** un SMS simulé au résultat inconnu, **When** le traitement continue, **Then** ce SMS
   n'est jamais relancé automatiquement, comme avec un vrai téléphone.
3. **Given** un SMS dont l'échéance est très courte, **When** le téléphone simulé est
   injoignable assez longtemps, **Then** le SMS expire et apparaît comme tel.
4. **Given** la démo en cours, **When** l'utilisateur lit le journal affiché, **Then** il ne voit
   aucun texte de SMS, seulement des événements, comme avec `serve`.

---

### User Story 3 - Envoyer ses propres SMS fictifs dans la démo (Priority: P2)

Pendant la démo, l'utilisateur soumet lui-même des SMS par l'API locale (avec les identifiants
affichés), ou consulte la file de la démo avec les commandes habituelles en désignant la base de
démo. Ses SMS suivent le même chemin que le trafic généré et finissent dans le tableau de bord.
Il peut ainsi tester un script ou une intégration sans risque.

**Why this priority**: utile pour tester une intégration, mais la démo a déjà de la valeur sans.

**Independent Test**: pendant la démo, soumettre un SMS par l'API vers un numéro fictif :
l'identifiant renvoyé passe à un état final dans le tableau de bord et par l'API, sans envoi.

**Acceptance Scenarios**:

1. **Given** la démo en cours, **When** l'utilisateur soumet un SMS par l'API avec les
   identifiants de la démo, **Then** la réponse est la même qu'avec `serve` et le SMS atteint un
   état final simulé.
2. **Given** la démo en cours, **When** l'utilisateur lance une commande de consultation de la
   file en désignant la base de démo, **Then** il voit les SMS de la démo, et jamais ceux de sa
   vraie base.
3. **Given** la démo en cours, **When** l'utilisateur lance une commande d'envoi réel (`bsms send`)
   sur la base de démo, **Then** la commande refuse, car cette base est réservée à la simulation.

---

### User Story 4 - Régler la démo (Priority: P3)

L'utilisateur peut choisir le port, le rythme du trafic (calme, normal, chargé), démarrer sans
historique ou sans trafic, et repartir d'une démo vierge.

**Why this priority**: confort ; les valeurs par défaut suffisent pour la plupart des usages.

**Independent Test**: lancer la démo avec un rythme chargé : il arrive nettement plus de SMS par
minute qu'avec le rythme par défaut.

**Acceptance Scenarios**:

1. **Given** le port par défaut déjà occupé, **When** l'utilisateur lance la démo, **Then** elle
   échoue avec un message qui propose de choisir un autre port.
2. **Given** l'option « sans trafic », **When** la démo tourne, **Then** seul l'historique et les
   SMS soumis par l'utilisateur apparaissent.
3. **Given** l'option de remise à zéro, **When** la démo démarre, **Then** l'ancienne base de démo
   est remplacée par une base neuve.

---

### User Story 5 - Voir la démo dans la console et sur le web (Priority: P2)

L'utilisateur lance `bsms demo --console` : la console (file, contacts, groupes) s'ouvre dans le
terminal et se met à jour au fil du trafic simulé, tandis que l'accueil et le tableau de bord
restent ouverts dans le navigateur. Il peut aussi ouvrir la console depuis un autre terminal avec
`bsms console --demo` pendant qu'une démo tourne.

**Why this priority**: la console est l'autre vue vivante de la file ; elle complète le web.

**Independent Test**: lancer `bsms demo --console`, ouvrir le tableau de bord dans le navigateur :
les deux montrent les mêmes SMS et évoluent ensemble.

**Acceptance Scenarios**:

1. **Given** `bsms demo --console`, **When** la démo démarre, **Then** la console s'ouvre avec un
   bandeau « SIMULATION », et les adresses web et identifiants restent affichés dans la console.
2. **Given** la console de démo ouverte, **When** le générateur soumet des SMS, **Then** la console
   les affiche sans action de l'utilisateur, comme le tableau de bord.
3. **Given** la console de démo ouverte, **When** l'utilisateur quitte la console, **Then** la démo
   entière s'arrête proprement (code 0).
4. **Given** une démo lancée dans un terminal, **When** l'utilisateur lance `bsms console --demo`
   dans un autre, **Then** la console montre la base de démo avec le bandeau « SIMULATION », et
   jamais la vraie base.

---

### Edge Cases

- La vraie base de l'utilisateur ne doit jamais être utilisée par la démo, même si l'utilisateur
  désigne explicitement son chemin : la démo refuse une base qui n'est pas une base de démo.
- Un `bsms serve` réel tourne déjà sur le port par défaut : la démo ne doit ni l'arrêter ni le
  perturber ; elle échoue sur le port occupé et propose `--port`.
- Le téléphone réel est allumé et appairé : la démo ne le contacte jamais, ni par Bluetooth ni
  par aucun autre moyen.
- Deux démos lancées en même temps sur la même base de démo : la seconde échoue avec le même
  message que deux `serve` sur une même base.
- L'horloge de la machine avance ou recule pendant la démo : l'historique et le trafic restent
  cohérents (pas d'échéance antérieure à la mise en file).
- La rétention de la base de démo purge l'historique ancien comme pour une vraie base.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: Le système MUST fournir une commande `bsms demo` qui démarre une simulation
  complète : accueil, tableau de bord et API locale identiques à `serve`, avec un téléphone
  simulé à la place du téléphone réel.
- **FR-002**: La démo MUST NOT envoyer de SMS ni contacter de téléphone, ni par Bluetooth ni par
  aucun autre moyen, quels que soient les options et l'environnement.
- **FR-003**: La démo MUST utiliser une base dédiée, marquée comme base de démo, distincte de la
  vraie base ; elle MUST refuser de démarrer sur une base non marquée.
- **FR-004**: Les commandes d'envoi réel MUST refuser d'utiliser une base marquée comme base de
  démo, avec un message qui l'explique.
- **FR-005**: Au démarrage, la démo MUST afficher « SIMULATION : aucun SMS ne sera envoyé »,
  l'adresse de l'accueil, celle du tableau de bord et les identifiants de l'API de la démo.
- **FR-006**: L'accueil, le tableau de bord et le résumé JSON MUST indiquer visiblement qu'il
  s'agit d'une simulation.
- **FR-007**: Au premier démarrage, la démo MUST créer un historique fictif couvrant les 7
  derniers jours, avec une activité variable selon l'heure et le jour, et des SMS dans chaque
  état final (envoyé, rejeté, inconnu, expiré, DLQ).
- **FR-008**: Pendant la démo, un générateur MUST soumettre en continu des SMS fictifs variés :
  destinataires uniques et groupes, priorités et échéances différentes, textes courts et longs
  (plusieurs segments).
- **FR-009**: Le téléphone simulé MUST accepter la plupart des SMS après un délai réaliste, en
  rejeter une partie, donner parfois un résultat inconnu, et devenir parfois injoignable pendant
  un moment.
- **FR-010**: Les SMS de la démo MUST suivre exactement les règles de la vraie file : priorités,
  échéances, reprises, DLQ, et aucune relance automatique d'un résultat inconnu.
- **FR-011**: Tous les numéros, noms, contacts et groupes de la démo MUST être fictifs, pris dans
  la plage de numéros fictifs du projet.
- **FR-012**: Le journal de la démo MUST suivre les mêmes règles que celui de `serve` : aucun
  texte de SMS ni contact, et chaque ligne MUST être identifiable comme simulée.
- **FR-013**: La démo MUST accepter le port d'écoute, le rythme du trafic (calme, normal, chargé),
  l'absence d'historique, l'absence de trafic et la remise à zéro de la base de démo.
- **FR-014**: La démo MUST écouter uniquement sur la boucle locale et exiger une authentification,
  comme `serve`.
- **FR-015**: La démo MUST s'arrêter proprement sur Ctrl+C ou SIGTERM et sortir avec le code 0.
- **FR-016**: La base de démo MUST être permanente, à un emplacement dédié à côté de la vraie
  base : elle est créée au premier lancement, puis réutilisée et complétée aux lancements suivants
  (l'historique n'est créé que si la base est neuve), et reste consultable démo arrêtée. La remise
  à zéro (FR-013) la remplace par une base neuve.

- **FR-017**: La base de démo MUST contenir une trentaine de contacts fictifs à fiche complète
  (identifiant client, e-mail, nom affiché, organisation, fonction…) répartis en quelques groupes,
  dont quelques contacts ayant refusé les SMS ; le générateur MUST viser parfois ces contacts, et
  ces envois MUST être refusés exactement comme sur une vraie base.
- **FR-018**: `bsms demo --console` MUST ouvrir la console dans le même processus que la démo,
  à la place du journal, avec le trafic simulé en fond et l'accueil, le tableau de bord et l'API
  toujours servis ; quitter la console MUST arrêter la démo proprement (code 0).
- **FR-019**: `bsms console --demo` MUST ouvrir la console sur la base de démo ; la console MUST
  afficher un bandeau « SIMULATION » dès qu'elle travaille sur une base de démo.

### Key Entities

- **Base de démo** : base de la file, des contacts et des réglages, marquée comme réservée à la
  simulation ; contient l'historique fictif, le trafic généré et les SMS soumis par l'utilisateur.
- **Téléphone simulé** : remplace le téléphone réel ; décide, pour chaque SMS, d'un délai et d'un
  résultat (accepté, rejeté, inconnu, injoignable) selon des proportions réalistes.
- **Générateur de trafic** : soumet des SMS fictifs à un rythme choisi (calme, normal, chargé),
  vers des contacts et groupes fictifs.
- **Historique fictif** : SMS déjà terminés, répartis sur 7 jours, qui donnent du relief aux
  barres et aux écarts du tableau de bord dès l'ouverture.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Depuis une installation neuve, sans téléphone, l'utilisateur voit un tableau de bord
  peuplé en moins de 30 secondes après avoir lancé une seule commande.
- **SC-002**: Avec le rythme par défaut, au moins 5 nouveaux SMS apparaissent dans le fil
  d'activité chaque minute.
- **SC-003**: En 5 minutes de démo avec le rythme par défaut, chaque état de SMS et chaque état du
  service apparaissent au moins une fois.
- **SC-004**: Aucun SMS réel n'est envoyé et aucun téléphone n'est contacté, vérifié par des tests
  automatiques et sur une machine dont le Bluetooth est actif.
- **SC-005**: La vraie base de l'utilisateur reste strictement inchangée après une démo.
- **SC-006**: Un tiers qui découvre le tableau de bord d'une démo comprend qu'il s'agit d'une
  simulation sans lire la documentation.

## Assumptions

- Les proportions par défaut du téléphone simulé sont d'environ 85 % acceptés, 6 % rejetés, 3 %
  inconnus, et des coupures du téléphone de quelques dizaines de secondes, quelques fois par
  heure ; elles visent le réalisme, pas l'exactitude.
- Le rythme « normal » soumet en moyenne une dizaine de SMS par minute, « calme » environ 3 et
  « chargé » environ 40, avec des rafales occasionnelles (envois de groupe).
- Les identifiants de l'API de la démo sont fixes et affichés (par exemple `demo` / `demo`) :
  la démo n'écoute qu'en local et ne contient que des données fictives.
- Le port par défaut de la démo est différent de celui de `serve` (par exemple 8090), pour qu'une
  démo et un `serve` réel puissent tourner en même temps.
- Le délai d'envoi simulé est de l'ordre d'une à quelques secondes par SMS, pour que la file soit
  visible.
- Une option de type `dry-run` sur `serve` avec la vraie base est hors périmètre : marquer de vrais
  SMS comme « envoyés » sans les envoyer serait trompeur et dangereux (principe III).
- La simulation de réception de SMS est hors périmètre ; elle viendra avec la fonctionnalité de
  réception.
