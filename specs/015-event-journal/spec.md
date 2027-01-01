# Feature Specification: Journal d'événements (consigner d'abord, diffuser ensuite)

**Feature Branch**: `015-event-journal`

**Created**: 2027-01-01

**Status**: Draft

**Input**: User description: « c'est très important que les événements soient d'abord consignés
dans la table puis dispatchés afin qu'ils soient captés, comme ça c'est homogène selon la façon
dont ça a été déclenché (cli, daemon, etc.) ». Aujourd'hui, seuls les événements vécus par
`bsms serve` existent, en mémoire (les 50 derniers) et dans son journal ; un envoi fait par
`bsms send`, une annulation, une relève `inbox fetch`, un effacement ou une action de la console
ne laissent aucune trace, et tout est perdu au redémarrage. Ce journal est aussi le socle des
webhooks (feature à venir) : un abonné ne doit manquer aucun événement.

## Clarifications

### Session 2027-01-01

- Q: Faut-il consigner aussi les changements du carnet d'adresses ? → A: Non, sauf la désinscription appliquée depuis un SMS reçu ; le carnet pourra être journalisé dans une feature ultérieure.
- Q: Un envoi à plusieurs destinataires consigne-t-il « SMS mis en file » une fois par SMS ou une fois par soumission ? → A: Une fois par SMS (100 événements pour un groupe de 100) ; la feature « envoi en lot » ajoutera un événement de lot.
- Q: La console a-t-elle un onglet pour le journal ? → A: Oui : onglet 7 « journal » en lecture seule, mis à jour en direct, filtrable avec `/`, `Entrée` ouvre le SMS concerné.
- Q: Combien de temps garder les événements ? → A: Même durée que l'historique des envois (réglage existant, 30 jours par défaut) ; pas de réglage séparé.
- Q: Consigne-t-on chaque tentative d'envoi d'un SMS ? → A: Non : « mis en file » puis l'issue ; les connexions impossibles et le délai avant nouvel essai restent consignés comme aujourd'hui.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Tout ce qui arrive est consigné, quelle que soit son origine (Priority: P1)

L'utilisateur envoie un SMS avec `bsms send`, en annule un autre dans la console, relève ses SMS
reçus avec `bsms inbox fetch`, pendant que `bsms serve` tourne. Chacun de ces faits est consigné
dans la base locale, au moment même où il se produit, avec sa date, son origine (CLI, serve, API,
console, démo), son niveau et ce qu'il concerne (identifiant du SMS, nombre, cause) — jamais de
numéro ni de texte. Un fait et sa trace sont indissociables : si l'un est enregistré, l'autre
aussi ; si l'un échoue, aucun des deux n'existe.

**Why this priority**: c'est le principe demandé ; sans consignation fiable, aucune diffusion
homogène ni aucun webhook n'est possible.

**Independent Test**: faire un envoi par `bsms send`, une annulation par `bsms queue cancel`, une
relève par `bsms inbox fetch`, puis lister le journal : les trois faits y sont, avec leur
origine, dans l'ordre où ils se sont produits ; recommencer après un redémarrage : rien n'a
disparu.

**Acceptance Scenarios**:

1. **Given** aucune instance de `serve`, **When** `bsms send` envoie un SMS, **Then** le journal
   contient la prise en charge puis l'issue (envoyé, rejeté, inconnu…) de ce SMS, d'origine CLI.
2. **Given** un SMS en attente, **When** l'utilisateur l'annule (CLI, console ou API), **Then** le
   journal contient « annulé » avec l'origine correspondante.
3. **Given** une erreur d'écriture de la base pendant un changement d'état, **When** le changement
   échoue, **Then** aucun événement n'est consigné pour lui ; et inversement aucun changement
   d'état n'est enregistré sans son événement.
4. **Given** n'importe quel événement consigné, **When** on l'examine, **Then** il ne contient ni
   numéro de téléphone, ni texte de SMS, ni nom de contact.

---

### User Story 2 - Une seule diffusion, depuis le journal (Priority: P1)

Tout ce qui montre des événements les lit dans le journal, et seulement là : le journal de
`bsms serve` (terminal, journald, JSON), le fil d'activité du tableau de bord web, l'affichage en
direct de `bsms queue poll` et de `bsms send`. Ainsi un envoi fait par la CLI apparaît aussi dans
le journal de `serve` et sur le fil web, exactement comme un envoi fait par `serve` lui-même.

**Why this priority**: c'est la moitié « diffuser ensuite » du principe ; c'est ce qui rend la
vue homogène et prépare les webhooks.

**Independent Test**: `bsms serve` tourne ; dans un autre terminal, `bsms queue cancel 12` :
en moins de 2 secondes, la ligne « annulé #12 (cli) » apparaît dans le journal de `serve` et sur
le fil du tableau de bord ; après redémarrage de `serve`, le fil web montre encore les derniers
événements.

**Acceptance Scenarios**:

1. **Given** `serve` lancé, **When** un événement est consigné par un autre processus, **Then**
   `serve` l'écrit dans son journal et le pousse sur le fil web en moins de 2 secondes, une seule
   fois.
2. **Given** `serve` redémarré, **When** le tableau de bord s'ouvre, **Then** le fil montre les
   derniers événements consignés (y compris ceux d'avant le redémarrage), sans doublon.
3. **Given** `serve` arrêté pendant qu'une commande CLI consigne des événements, **When** `serve`
   redémarre, **Then** il ne réécrit pas dans son journal les événements d'avant son démarrage
   (ils restent consultables dans le journal d'événements).
4. **Given** un événement consigné, **When** il est affiché (terminal, web, JSON), **Then** son
   libellé, son niveau et son icône sont les mêmes partout.

---

### User Story 3 - Consulter et suivre le journal (Priority: P2)

L'utilisateur consulte l'historique des événements depuis la CLI, le filtre (période, SMS
donné, niveau), le suit en direct comme un `tail -f`, ou le lit depuis un script par l'API locale
avec un curseur (« tout ce qui suit l'événement n »), sans jamais rien manquer ni recevoir deux
fois.

**Why this priority**: rend le journal utile au quotidien (« qu'est-il arrivé au SMS #42 ? ») et
fournit l'interface sur laquelle les webhooks s'appuieront.

**Independent Test**: `bsms events --sms 42` retrace l'histoire du SMS #42 ; `bsms events --follow`
et l'onglet « journal » de la console affichent un nouvel événement dès qu'il est consigné ; `GET /events?after=<n>` renvoie exactement
les événements suivants.

**Acceptance Scenarios**:

1. **Given** des événements consignés, **When** `bsms events` est lancé, **Then** les plus récents
   s'affichent (date, origine, niveau, libellé, SMS concerné, nombre ou cause), `--json` en donne
   la forme complète.
2. **Given** `--since`, `--sms <id>` ou `--level warn`, **When** la commande s'exécute, **Then**
   seuls les événements correspondants s'affichent.
3. **Given** `bsms events --follow`, **When** un événement est consigné par n'importe quel
   processus, **Then** il s'affiche en moins de 2 secondes ; Ctrl-C arrête proprement.
4. **Given** un client de l'API qui a lu jusqu'à l'événement n, **When** il demande la suite,
   **Then** il reçoit les événements d'identifiant supérieur à n, dans l'ordre, par pages, sans
   trou ni doublon, même si des événements sont consignés pendant sa lecture.

---

### User Story 4 - Conservation et entretien automatique (Priority: P3)

Le journal est nettoyé comme l'historique des envois : ce qui dépasse la durée de conservation
est effacé. `bsms serve`, qui tourne des semaines, fait ce nettoyage régulièrement (aujourd'hui,
l'historique des envois n'est nettoyé qu'à l'ouverture de la base) et consigne ce qu'il a effacé
(nombres seulement).

**Why this priority**: évite une base qui grossit sans fin, sans urgence pour l'usage courant.

**Independent Test**: avec une conservation courte et une horloge avancée, `serve` efface les
SMS terminés et les événements trop anciens sans redémarrer, et le journal contient un événement
« historique nettoyé » avec les nombres effacés.

**Acceptance Scenarios**:

1. **Given** des événements plus anciens que la durée de conservation, **When** le nettoyage
   passe (ouverture de la base ou cycle régulier de `serve`), **Then** ils sont effacés.
2. **Given** `serve` lancé depuis plusieurs jours, **When** des SMS terminés dépassent la
   conservation, **Then** ils sont effacés sans redémarrage, et un événement donne les nombres.
3. **Given** un nettoyage qui n'efface rien, **When** il passe, **Then** aucun événement n'est
   consigné.

---

### Edge Cases

- Plusieurs processus consignent en même temps (serve, CLI, console) : aucun événement perdu,
  ordre global cohérent (identifiants croissants).
- Événement sans changement d'état (connexion impossible, téléphone de retour, relève impossible,
  démarrage/arrêt de `serve`) : consigné seul.
- Base en lecture seule ou disque plein : l'action échoue avec l'erreur habituelle ; rien n'est
  consigné ni diffusé à moitié.
- Un abonné (fil web, `--follow`, client API) lent ou déconnecté ne bloque jamais l'envoi ni la
  consignation.
- Un client API dont le curseur désigne un événement déjà effacé par la conservation : il reçoit
  la suite disponible et une indication qu'une partie a été effacée.
- Passe d'envoi interrompue (Ctrl-C, coupure) : les événements déjà consignés restent, ceux du
  SMS en cours suivent la règle existante (résultat inconnu).
- Base de démo : ses événements restent dans la base de démo, marqués « démo », jamais dans la
  vraie base.
- Mise à jour d'une base existante : le journal démarre vide, sauf une reprise unique des issues
  des SMS terminés encore conservés, pour que le fil web ne soit pas vide au premier démarrage.
- Mode masqué : le journal ne contenant aucune donnée personnelle, l'affichage est identique.

## Requirements *(mandatory)*

### Functional Requirements

**Consignation**

- **FR-001**: Le système MUST consigner chaque événement dans la base locale avant toute
  diffusion ; aucun affichage, journal de `serve`, fil web ou client ne doit recevoir un
  événement qui n'est pas consigné.
- **FR-002**: Un événement lié à un changement d'état (SMS mis en file, envoyé, rejeté, annulé,
  rejoué, effacé, SMS reçu, désinscription appliquée, effacements) MUST être consigné dans la
  même opération atomique que ce changement : les deux réussissent ou aucun.
- **FR-003**: Chaque événement MUST porter : un identifiant croissant unique, la date, l'origine
  (`cli`, `serve`, `api`, `console`, `demo`), le nom de l'événement, le niveau (info,
  avertissement, erreur) et, selon le cas, la file, l'identifiant du SMS envoyé ou reçu, la
  priorité, l'état, un nombre, une cause et un délai avant nouvel essai.
- **FR-004**: Un événement MUST NOT contenir de numéro de téléphone, de texte de SMS, de nom ou
  d'alias de contact, ni d'adresse Bluetooth ; une cause issue d'une erreur MUST être nettoyée de
  tout numéro avant consignation.
- **FR-005**: Le journal MUST couvrir au moins : les événements actuels de `serve` (démarrage,
  arrêt, envoyé, rejeté, résultat inconnu, expiré, connexion impossible, téléphone de retour) et
  de la réception (SMS reçu, relève, relève impossible, remis en non lu, SMS reçus effacés) ; et
  en plus : SMS mis en file, annulé, priorité changée, rejoué depuis la DLQ, SMS effacé, file
  vidée, historique nettoyé, SMS reçus purgés, désinscription appliquée depuis un SMS reçu.
- **FR-005a**: « SMS mis en file » MUST être consigné une fois par SMS, y compris pour un envoi à
  un groupe ou à plusieurs destinataires, chaque événement portant l'identifiant de son SMS.
- **FR-005b**: Les tentatives d'envoi d'un SMS MUST NOT être consignées une à une ; l'histoire d'un
  SMS est « mis en file » puis son issue, les échecs de connexion (avec délai avant nouvel essai)
  restant des événements à part.
- **FR-006**: Les événements MUST être consignés quel que soit le déclencheur : `bsms send`,
  `bsms queue …`, `bsms inbox …`, la console, l'API, `serve`, la démo.

**Diffusion**

- **FR-007**: Le journal de `serve` (terminal, logfmt, `--json`) et le fil d'activité du tableau
  de bord MUST être alimentés en lisant le journal d'événements, y compris les événements
  consignés par d'autres processus, en moins de 2 secondes, chacun une seule fois.
- **FR-008**: Au démarrage, `serve` MUST reprendre le fil web à partir des derniers événements
  consignés (remplace la reconstitution actuelle à partir des SMS terminés) et MUST NOT réécrire
  dans son propre journal les événements antérieurs à son démarrage.
- **FR-009**: L'affichage en direct de `bsms send` et `bsms queue poll` MUST montrer les
  événements après leur consignation, avec les mêmes libellés, niveaux et icônes qu'ailleurs.
- **FR-010**: Une diffusion lente ou en échec (client web, suivi, API) MUST NOT retarder l'envoi
  ni la consignation.

**Consultation**

- **FR-011**: `bsms events` MUST lister les événements, du plus récent au plus ancien par défaut,
  avec `--since <durée|date>`, `--until <date>`, `--sms <id>`, `--received <id>`, `--level
  info|warn|error`, `--name <événement>` (répétable), `--source`, `--limit` (défaut 50) et
  `--json`.
- **FR-012**: `bsms events --follow` MUST afficher les nouveaux événements dès leur consignation
  (moins de 2 secondes), par ordre d'identifiant, jusqu'à Ctrl-C (code 0) ; `--json` donne une
  ligne JSON par événement.
- **FR-012a**: La console MUST offrir un onglet 7 « journal » (aussi `:events` / `:journal`) en
  lecture seule : événements les plus récents en tête, nouveaux événements visibles en moins de
  2 secondes, filtre `/` (nom, origine, niveau, n° de SMS), `Entrée` sur un événement lié à un SMS
  envoyé ou reçu ouvre ce SMS dans son onglet ; mêmes libellés, niveaux et icônes qu'ailleurs.
- **FR-013**: L'API locale MUST exposer `GET /events` (mêmes filtres, authentification identique
  aux autres routes) avec un curseur `after=<id>` : réponse triée par identifiant croissant,
  paginée, contenant l'identifiant du dernier événement renvoyé, sans trou ni doublon ; en démo,
  la réponse porte la mention de simulation.
- **FR-014**: Si le curseur demandé est antérieur au plus ancien événement conservé, la réponse
  MUST le signaler (événements effacés par la conservation) et renvoyer la suite disponible.
- **FR-015**: La spécification OpenAPI et l'aide de la CLI MUST documenter le journal, ses
  événements, leurs champs et leurs niveaux.

**Conservation**

- **FR-016**: Les événements MUST être conservés selon la même durée que l'historique des envois
  (réglage existant, 30 jours par défaut) et effacés au-delà.
- **FR-017**: `serve` MUST nettoyer régulièrement (au moins une fois par heure) l'historique des
  envois et le journal selon cette durée, sans redémarrage, et consigner un événement
  « historique nettoyé » avec les nombres effacés, seulement si quelque chose a été effacé.
- **FR-018**: À la mise à jour d'une base existante, le journal MUST être créé sans perte de
  données et recevoir une seule fois les issues des SMS terminés encore conservés (origine
  « reprise »), pour que le fil web ne démarre pas vide.

### Key Entities

- **Événement**: fait consigné, immuable une fois écrit. Attributs : identifiant croissant,
  date, origine, nom, niveau, file, SMS envoyé concerné, SMS reçu concerné, priorité, état,
  nombre, cause, délai avant nouvel essai. Jamais de donnée personnelle. Effacé seulement par la
  conservation.
- **Curseur de lecture**: identifiant du dernier événement lu par un lecteur (serve pour son
  journal et son fil, `--follow`, client de l'API) ; permet de reprendre sans trou ni doublon.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: 100 % des actions testées (envoi, annulation, rejeu, priorité, effacement, relève,
  purge, désinscription), déclenchées par chacune des origines (CLI, console, API, serve, démo),
  laissent exactement un événement attendu dans le journal.
- **SC-002**: Un événement consigné par un autre processus apparaît dans le journal de `serve`, le
  fil web et `bsms events --follow` en moins de 2 secondes dans 95 % des cas.
- **SC-003**: Après arrêt brutal et redémarrage de `serve`, 0 événement consigné n'est perdu ; un
  lecteur API qui reprend avec son curseur ne reçoit ni trou ni doublon.
- **SC-004**: 0 numéro, texte de SMS, nom de contact ou adresse Bluetooth dans le journal, vérifié
  par test sur toutes les sortes d'événements.
- **SC-005**: Le débit d'envoi de la file ne baisse pas de plus de 5 % avec la consignation.
- **SC-006**: `bsms events --sms <id>` retrace l'histoire complète d'un SMS (mise en file →
  issue) en une seule commande.
- **SC-007**: Sur un `serve` resté lancé 3 jours avec une conservation d'un jour, l'historique et
  le journal ne contiennent rien de plus vieux qu'un jour plus un cycle de nettoyage.

## Assumptions

- Les modifications du carnet (contacts, groupes, imports, refus posé à la main) ne sont pas
  journalisées dans cette feature (clarification Q1), à l'exception de la désinscription
  appliquée depuis un SMS reçu ; elles pourront l'être plus tard.
- Les requêtes HTTP restent tracées dans le journal de `serve` comme aujourd'hui, mais ne sont pas
  des événements consignés.
- La durée de conservation est partagée avec l'historique des envois ; pas de réglage séparé
  (clarification Q4) : un événement ne survit jamais au SMS envoyé qu'il concerne.
- Les webhooks (feature à venir) liront le journal avec leur propre curseur ; ils ne font pas
  partie de cette feature.
- La reprise unique (FR-018) ne reconstitue que les issues finales des SMS terminés ; les étapes
  intermédiaires passées ne sont pas reconstituées.
- Volume attendu : quelques milliers d'événements par jour au plus ; la consultation reste
  instantanée à ce volume.
