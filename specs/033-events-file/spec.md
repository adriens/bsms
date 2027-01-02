# Feature Specification: Journal d'événements en fichier JSON Lines (`events.file`)

**Feature Branch**: `033-events-file`

**Created**: 2027-01-02

**Status**: Draft

**Input**: User description: #177 : écrire le journal d'événements dans un fichier JSON Lines,
sur le modèle d'`inbox.file`, pour le suivre sans API ni processus (tail -F, collecteurs de
logs, logrotate), quel que soit le processus bsms qui produit l'événement.

## Contexte

- Tout ce qui arrive dans bsms est consigné dans le journal de la base, dans la même
  transaction que le changement : mise en file, envoi, rejet, relève, réception, réseau,
  mesh, sauvegarde… Chaque événement a un numéro d'ordre (`seq`) croissant, une origine (`cli`,
  `serve`, `api`, `console`, `demo`) et un niveau. Il ne contient aucune donnée personnelle.
- Aujourd'hui, on le lit par `bsms events` (dont `--follow`), `GET /events`, le flux SSE, la
  console et le tableau de bord. Tous demandent de lancer bsms ou d'interroger l'API.
- `inbox.file` (030) écrit déjà chaque nouveau SMS reçu dans un fichier JSON Lines, suivi par
  `tail -F` et tourné par logrotate. Il n'existe rien d'équivalent pour le journal.
- Les collecteurs de logs (Vector, Fluent Bit, Promtail, journald via un script) et les outils
  de workflow qui surveillent un fichier savent tous suivre un fichier JSON Lines.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Suivre le journal dans un fichier (Priority: P1)

L'utilisateur active le réglage avec un chemin de fichier. À partir de là, chaque événement du
journal y est ajouté sur une ligne JSON : ceux de `serve`, ceux des commandes qu'il lance, ceux
de l'API et de la console. Un `tail -F` sur le fichier, ou un collecteur de logs, voit tout ce
que `bsms events --follow` montrerait, dans le même ordre, sans lancer bsms ni interroger l'API.

**Why this priority**: c'est toute la valeur de la feature : un journal consultable et
collectable par les outils standards.

**Independent Test**: activer le réglage, envoyer un SMS en file, lancer une relève, puis
comparer le fichier à `bsms events --json` sur la même période : mêmes événements, même ordre,
mêmes champs.

**Acceptance Scenarios**:

1. **Given** le réglage désactivé (défaut), **When** des événements sont produits, **Then**
   aucun fichier n'est créé.
2. **Given** le réglage activé, **When** une commande CLI, `serve`, l'API ou la console produit
   un événement, **Then** une ligne est ajoutée au fichier en moins de 2 secondes, avec le même
   objet que l'élément correspondant de `bsms events --json`.
3. **Given** plusieurs processus bsms qui produisent des événements en même temps, **When** on
   relit le fichier, **Then** chaque événement y figure exactement une fois, dans l'ordre
   croissant des `seq`, et aucune ligne n'est coupée ou mêlée à une autre.
4. **Given** le réglage activé alors que le journal contient déjà des événements, **When** le
   fichier est créé, **Then** il ne contient que les événements produits après l'activation.
5. **Given** un chemin relatif ou invalide, **When** l'utilisateur règle `events.file`,
   **Then** le réglage est refusé (code 2) avec un exemple de chemin valide ; `~` est accepté.

---

### User Story 2 - Aucune perte en cas d'incident (Priority: P2)

Le disque est plein, les droits du dossier ont changé, ou un processus bsms s'arrête juste
après avoir enregistré un événement. Les événements restent dans la base. Dès que l'écriture
redevient possible, le prochain processus bsms qui écrit dans le journal, ou `serve` s'il
tourne, complète le fichier avec les lignes manquantes, dans l'ordre, sans doublon.

**Why this priority**: un fichier à trous ne peut pas servir d'audit ni d'entrée à un
collecteur ; c'est la différence avec une simple redirection de sortie.

**Independent Test**: rendre le fichier impossible à écrire, produire des événements, rétablir
l'écriture, produire un nouvel événement : le fichier contient tous les événements, dans
l'ordre, une seule fois.

**Acceptance Scenarios**:

1. **Given** une écriture impossible, **When** un événement est produit, **Then** l'action en
   cours (envoi, relève, commande) n'échoue pas à cause du fichier ; l'échec est signalé sur
   stderr et une seule fois dans le journal tant qu'il dure.
2. **Given** des événements non écrits, **When** l'écriture redevient possible et qu'un
   processus bsms écrit un nouvel événement, **Then** les lignes manquantes sont ajoutées
   avant la nouvelle, dans l'ordre des `seq`, sans doublon.
3. **Given** `serve` qui tourne, **When** l'écriture redevient possible sans autre activité,
   **Then** le fichier est complété sous une minute.
4. **Given** des événements non écrits effacés entre-temps par la conservation du journal,
   **When** le fichier est complété, **Then** il reprend au plus ancien événement encore en
   base, et l'écart est signalé une fois (nombre d'événements perdus).

---

### User Story 3 - Rotation et changement de fichier (Priority: P3)

L'administrateur fait tourner le fichier avec logrotate (renommage, ou copie puis vidage), ou
change le chemin du réglage. bsms continue d'écrire dans le fichier au chemin réglé, sans rien
perdre ni réécrire.

**Why this priority**: indispensable dans la durée, mais sans effet sur les premiers usages.

**Independent Test**: renommer le fichier, produire un événement : un nouveau fichier est créé
avec ce seul événement ; l'ancien n'est pas modifié. Même chose avec un vidage du fichier.

**Acceptance Scenarios**:

1. **Given** le fichier renommé ou vidé par logrotate, **When** un événement est produit,
   **Then** il est écrit dans le fichier au chemin réglé (recréé si besoin), et aucun événement
   déjà écrit n'est réécrit.
2. **Given** un changement de chemin, **When** un événement est produit, **Then** il va dans
   le nouveau fichier, qui commence à ce changement ; l'ancien n'est plus touché.
3. **Given** le réglage vidé, **When** des événements sont produits, **Then** plus rien n'est
   écrit et le fichier existant reste en place.

---

### Edge Cases

- Le réglage est modifié pendant que `serve` tourne : pris en compte au plus tard à
  l'événement suivant, sans redémarrage.
- Un processus ouvre la base en lecture seule ou n'écrit aucun événement : il n'écrit rien dans
  le fichier.
- La base de démo (`bsms demo`) a ses propres réglages : le fichier n'est alimenté que si
  `events.file` est réglé sur cette base.
- Le fichier pointe vers le même chemin qu'`inbox.file` : refusé (code 2), les deux formats ne
  doivent pas se mêler.
- Un très gros rattrapage (des milliers d'événements non écrits) : le fichier est complété
  sans bloquer l'envoi ni la relève plus de quelques secondes.
- L'horloge recule : l'ordre du fichier reste celui des `seq`, pas celui des dates.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: Un réglage `events.file` MUST donner le chemin du fichier ; vide par défaut
  (désactivé). Seul un chemin absolu, ou commençant par `~`, MUST être accepté (sinon code 2).
- **FR-002**: Chaque événement du journal produit après l'activation MUST être ajouté au
  fichier sur une ligne JSON, avec exactement l'objet de `bsms events --json` pour cet
  événement (dont `seq`, `time`, `event`, `source`, `level`).
- **FR-003**: Tous les processus bsms qui écrivent dans le journal (CLI, `serve`, API, console,
  démo) MUST alimenter le fichier.
- **FR-004**: Chaque événement MUST figurer une seule fois dans le fichier, dans l'ordre
  croissant des `seq`, sans ligne coupée, même avec plusieurs processus simultanés.
- **FR-005**: La position atteinte dans le fichier MUST être mémorisée dans la base, pour que
  n'importe quel processus complète les lignes manquantes après un échec ou un arrêt.
- **FR-006**: `serve` MUST compléter le fichier en moins d'une minute après le retour de
  l'écriture, même sans nouvel événement.
- **FR-007**: Un échec d'écriture MUST NOT faire échouer l'action en cours ; il MUST être
  signalé sur stderr et par un événement `events_file_failed` (warn), une seule fois par série
  d'échecs.
- **FR-008**: Des événements effacés par la conservation avant d'avoir été écrits MUST être
  signalés une fois par un événement (nombre perdus), puis l'écriture reprend au plus ancien
  encore en base.
- **FR-009**: bsms MUST NOT réécrire, tronquer ni effacer le fichier ; il MUST suivre un fichier
  renommé ou vidé par logrotate en écrivant au chemin réglé.
- **FR-010**: Le fichier MUST être créé en `0600` et son dossier en `0700` s'il n'existe pas.
- **FR-011**: Le fichier MUST NOT contenir de donnée personnelle (ni numéro, ni texte, ni alias,
  ni adresse Bluetooth), comme le journal lui-même.
- **FR-012**: Un changement de chemin MUST faire commencer le nouveau fichier au changement ;
  un même chemin qu'`inbox.file` MUST être refusé (code 2).
- **FR-013**: `bsms about` et `/health` MUST indiquer si le fichier est actif et la dernière
  erreur éventuelle, sans son contenu.
- **FR-014**: La documentation (README, skill) MUST décrire le réglage, le format, la rotation
  et un exemple de suivi (`tail -F … | jq`).

### Key Entities

- **Réglage `events.file`**: chemin du fichier, vide = désactivé ; propre à chaque base.
- **Position du fichier**: dernier `seq` écrit et chemin correspondant ; gardée dans la base,
  partagée par tous les processus.
- **Ligne du fichier**: un événement du journal, au format de `bsms events --json`.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: 100 % des événements produits après l'activation figurent dans le fichier, une
  seule fois et dans l'ordre, y compris avec trois processus bsms actifs en même temps.
- **SC-002**: Un événement apparaît dans le fichier en moins de 2 secondes dans 95 % des cas.
- **SC-003**: Après un échec d'écriture de n'importe quelle durée, le fichier est complet moins
  d'une minute après le retour de l'écriture quand `serve` tourne.
- **SC-004**: Aucun envoi ni aucune relève n'échoue ou n'est retardé de plus d'une seconde à
  cause du fichier.
- **SC-005**: Un utilisateur suit le journal avec une seule commande (`tail -F … | jq`) après
  un seul réglage.

## Assumptions

- Pas de remplissage rétroactif : l'historique antérieur s'exporte par `bsms events --json` ou
  `GET /events`.
- Pas de filtre par niveau ou par nom dans le réglage : le filtrage se fait en aval (`jq`,
  collecteur). Pas de rotation intégrée : logrotate s'en charge.
- Le format est celui du journal actuel ; il suivra le schéma d'événement versionné du jalon
  « Intégrations workflow » (#83) quand celui-ci sera défini.
- `inbox.file` reste inchangé et indépendant.
- La conservation du journal (`retention`) s'applique à la base, jamais au fichier.
