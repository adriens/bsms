# Feature Specification: File d'attente de SMS avec TTL et priorité

**Feature Branch**: `002-sms-queue`

**Created**: 2026-12-31

**Status**: Draft

**Input**: User description: "Ajouter une file d'attente de SMS à bsms, sur le modèle de /home/adriens/Github/hsms : mise en file, priorité, TTL (expiration des messages non envoyés), traitement de la file vers le téléphone Bluetooth"

## User Scenarios & Testing *(mandatory)*

## Clarifications

### Session 2026-12-31

- Q: `send` reste-t-il immédiat ou passe-t-il toujours par la file ? → A: `send` reste
  immédiat ; `send --queue` met en file.
- Q: Quels niveaux de priorité ? → A: `low` (défaut), `high`, `urgent`.
- Q: Combien de temps garder l'historique (numéros et textes) ? → A: durée configurable,
  30 jours par défaut, purge automatique.
- Q: Une ou plusieurs files ? → A: une seule file pour l'instant, nommée `default` ; le
  modèle prévoit d'autres files nommées plus tard.
- Q: Un SMS plus prioritaire mis en file pendant une passe passe-t-il devant les SMS restants
  de cette passe ? → A: oui ; `urgent` est une priorité absolue (ex. alertes de sécurité) :
  avant chaque SMS, la passe reprend le plus prioritaire en attente, y compris ceux arrivés en
  cours de passe.
- Q: En traitement continu, téléphone injoignable, quel délai maximal entre deux tentatives
  de connexion ? → A: délai croissant plafonné à 30 s, pour tous les SMS.
- Q: Plusieurs instances de bsms en même temps ? → A: un seul transfert Bluetooth à la fois
  sur la machine, y compris pour `send` immédiat, qui attend son tour.
- Q: Comment renvoyer un SMS rejeté, au résultat inconnu ou expiré ? → A: rejeu explicite
  depuis la DLQ (vue de l'historique) : nouveau SMS, soumis au TTL ; listing efficace de la
  DLQ (une ligne par SMS, cause, total par état).
- Q: Comment le traitement continu journalise-t-il ses événements ? → A: une ligne lisible
  horodatée par événement ; avec `--json`, un objet JSON par ligne.
- Q: Si aucun traitement continu ne tourne, un SMS `urgent` mis en file part-il seul ? → A:
  non, il faut une passe ou un traitement continu ; mais la mise en file d'un `urgent`
  affiche un message dédié rappelant de lancer le traitement.

### User Story 1 - Mettre un SMS en file et le délivrer plus tard (Priority: P1)

L'utilisateur (ou un script, une tâche planifiée) veut confier un SMS à bsms même quand le
téléphone n'est pas joignable (Bluetooth coupé, téléphone hors de portée, PC en veille). Le SMS
est enregistré dans une file locale durable, puis délivré au téléphone lors d'une passe de
traitement de la file. Un échec passager (téléphone absent) ne perd pas le SMS : il reste en
attente et sera retenté.

**Why this priority**: c'est la valeur centrale de la file : ne plus perdre un SMS parce que le
téléphone n'était pas là au bon moment.

**Independent Test**: téléphone éteint, mettre un SMS en file (réponse immédiate avec un
identifiant) ; lancer une passe → le SMS reste en attente ; rallumer le téléphone, relancer une
passe → le SMS est accepté par le téléphone et passe dans l'historique.

**Acceptance Scenarios**:

1. **Given** un téléphone injoignable, **When** l'utilisateur lance `send --queue`, **Then** bsms
   répond sans accéder au Bluetooth, avec l'identifiant du SMS, et le SMS est « en attente ».
2. **Given** un SMS en attente et le téléphone joignable, **When** une passe est lancée,
   **Then** le SMS est poussé au téléphone, marqué « envoyé » s'il est accepté, et la passe se
   termine avec le code 0.
3. **Given** un SMS en attente et le téléphone injoignable, **When** une passe est lancée,
   **Then** le SMS reste « en attente », son nombre de tentatives et sa dernière erreur sont
   mis à jour, et la passe se termine avec le code « SMS encore en attente ».
4. **Given** des SMS en file, **When** l'ordinateur redémarre avant leur délivrance, **Then**
   ils sont toujours en file après le redémarrage.
5. **Given** un numéro ou un texte invalide (mêmes règles que `send`, dont la limite de 3 SMS),
   **When** l'utilisateur le met en file, **Then** rien n'est mis en file et le code est 2.
6. **Given** un SMS mis en file avec la priorité `urgent` (hors `--json`), **When** la mise en
   file réussit, **Then** un message dédié sur stderr rappelle qu'il ne partira qu'au prochain
   traitement de la file et indique la commande à lancer.

---

### User Story 2 - Faire expirer les SMS trop vieux (TTL) (Priority: P1)

Un SMS a une durée de validité : « j'arrive » n'a plus de sens trois heures plus tard.
L'utilisateur fixe un TTL (durée ou date/heure limite) à la mise en file ; passé ce délai, le
SMS n'est jamais envoyé et apparaît comme « expiré ».

**Why this priority**: sans TTL, une file qui se vide en retard enverrait des messages périmés,
ce qui est pire que de ne rien envoyer.

**Independent Test**: mettre en file avec un TTL de quelques secondes, téléphone injoignable ;
attendre l'échéance, rendre le téléphone joignable, lancer une passe → rien n'est envoyé, le SMS
est « expiré » dans l'historique.

**Acceptance Scenarios**:

1. **Given** aucun TTL précisé, **When** un SMS est mis en file, **Then** il expire 24 h après
   sa mise en file.
2. **Given** un TTL exprimé en durée (`30m`, `2h`) ou en date/heure absolue, **When** le SMS est
   mis en file, **Then** son échéance est calculée et affichée.
3. **Given** un TTL nul, négatif ou une date passée, **When** l'utilisateur met en file,
   **Then** erreur d'usage (code 2), rien n'est mis en file.
4. **Given** un SMS dont l'échéance est passée, **When** une passe est lancée, **Then** il n'est
   pas poussé au téléphone et passe à l'état « expiré ».
5. **Given** un SMS dont le transfert est déjà en cours au moment de l'échéance, **When**
   l'échéance arrive, **Then** le transfert n'est pas interrompu et son résultat est retenu.

---

### User Story 3 - Prioriser les SMS urgents (Priority: P2)

L'utilisateur indique qu'un SMS est prioritaire ; lors d'une passe, les SMS prioritaires partent
avant les autres. Il peut aussi changer la priorité d'un SMS encore en attente.

**Why this priority**: utile dès que la file s'allonge (téléphone longtemps absent), mais la
file fonctionne sans.

**Independent Test**: mettre en file A (`low`), B (`high`) puis C (`urgent`), téléphone
injoignable ; lancer une passe une fois le téléphone joignable → ordre d'envoi C, B, A.

**Acceptance Scenarios**:

1. **Given** aucune priorité précisée, **When** un SMS est mis en file, **Then** il a la
   priorité `low`.
2. **Given** plusieurs SMS en attente, **When** une passe est lancée, **Then** ils sont envoyés
   par priorité décroissante puis du plus ancien au plus récent.
3. **Given** un SMS en attente, **When** l'utilisateur change sa priorité, **Then** son rang
   dans la file change en conséquence, sans changer son identifiant.
4. **Given** un SMS envoyé, expiré, annulé ou en cours de transfert, **When** l'utilisateur
   change sa priorité, **Then** erreur, rien ne change.
5. **Given** une passe en cours avec des SMS `low` restants, **When** un SMS `urgent` est mis
   en file, **Then** il part juste après le transfert en cours, avant les `low` restants.

Niveaux de priorité : `low` (défaut), `high`, `urgent`, du moins au plus prioritaire.

---

### User Story 4 - Consulter et gérer la file (Priority: P3)

L'utilisateur liste les SMS en attente (identifiant, numéro, aperçu du texte, priorité,
échéance, tentatives, dernière erreur), consulte l'historique des SMS terminés (envoyés,
rejetés, résultat inconnu, expirés, annulés) et annule un SMS en attente.

**Why this priority**: indispensable pour l'exploitation, mais les stories 1 à 3 apportent déjà
la valeur principale.

**Independent Test**: mettre deux SMS en file, en annuler un, lister la file et l'historique
→ un en attente, un « annulé » dans l'historique.

**Acceptance Scenarios**:

1. **Given** des SMS en attente, **When** l'utilisateur liste la file, **Then** ils
   apparaissent dans l'ordre où ils seront envoyés.
2. **Given** des SMS terminés, **When** l'utilisateur consulte l'historique (avec filtre par
   état et limite), **Then** ils apparaissent du plus récent au plus ancien, avec leur état
   final et sa date.
3. **Given** un SMS en attente, **When** l'utilisateur l'annule, **Then** il ne sera jamais
   envoyé et apparaît « annulé » dans l'historique.
4. **Given** un SMS terminé ou en cours de transfert, **When** l'utilisateur l'annule,
   **Then** erreur, rien ne change.
5. **Given** l'option `--json`, **When** l'utilisateur liste la file ou l'historique,
   **Then** la sortie est un objet JSON unique sur stdout.
6. **Given** des SMS rejetés, au résultat inconnu ou expirés (la « DLQ »), **When**
   l'utilisateur liste la DLQ, **Then** chacun apparaît sur une ligne, du plus récent au plus
   ancien : identifiant, numéro, aperçu du texte, priorité, état final, cause (dernière
   erreur), tentatives, date de fin, et identifiant du rejeu s'il a déjà été rejoué ; un total
   par état conclut la liste.
7. **Given** un SMS de la DLQ, **When** l'utilisateur le rejoue (avec `--ttl` et `--priority`
   optionnels), **Then** un **nouveau** SMS en attente est créé (nouvel identifiant, même
   numéro et texte, même priorité par défaut, nouvelle échéance : TTL par défaut 24 h à
   partir du rejeu) ; l'original reste inchangé dans l'historique, lié au nouveau.
8. **Given** un SMS en attente, en cours, envoyé ou annulé, **When** l'utilisateur le rejoue,
   **Then** erreur, rien ne change.

---

### User Story 5 - Délivrer en continu (Priority: P3)

L'utilisateur laisse tourner un traitement continu de la file (terminal, service utilisateur) :
dès qu'un SMS est en attente et que le téléphone est joignable, il part. L'utilisateur peut
aussi suivre la file en direct depuis un autre terminal.

**Why this priority**: confort ; une passe ponctuelle (planifiée) couvre déjà le besoin.

**Independent Test**: lancer le traitement continu, téléphone hors de portée ; mettre un SMS en
file depuis un autre terminal ; ramener le téléphone → le SMS part sans autre action.

**Acceptance Scenarios**:

1. **Given** un traitement continu en cours, **When** un SMS est mis en file et le téléphone
   est joignable, **Then** le SMS est envoyé en quelques secondes.
2. **Given** un traitement continu en cours, **When** l'utilisateur l'interrompt (Ctrl-C) hors
   transfert, **Then** il s'arrête proprement ; pendant un transfert, le SMS concerné prend
   l'état « résultat inconnu ».
3. **Given** un traitement continu lancé avec `--json`, **When** des événements surviennent
   (envoi, échec de connexion, expiration…), **Then** chacun produit exactement une ligne JSON
   valide sur stdout ; sans `--json`, une ligne lisible horodatée sur stderr.

### Edge Cases

- Téléphone hors de portée pendant une passe : la passe s'arrête au premier échec de connexion,
  les SMS restants gardent leur rang et ne consomment pas de tentative.
- Le téléphone refuse un SMS (transfert en erreur) : état final « rejeté », jamais retenté.
- Résultat inconnu (délai ou interruption pendant le transfert) : état final « résultat
  inconnu », **jamais retenté automatiquement** (risque de doublon) ; l'utilisateur vérifie sur
  le téléphone et peut le rejouer explicitement depuis la DLQ (FR-019).
- Deux traitements de la file lancés en même temps (deux terminaux, service + passe manuelle),
  ou un `send` immédiat pendant une passe : chaque SMS est poussé au plus une fois et les
  transferts Bluetooth se font strictement un par un.
- Le même texte mis en file deux fois : deux SMS distincts (pas de dédoublonnage).
- Fichier de la file illisible, corrompu ou dossier non inscriptible : erreur explicite,
  code 1, aucun SMS envoyé.
- Changement d'heure système : l'échéance est absolue, fixée à la mise en file.
- Passe sur une file vide : rien à faire, code 0.
- Annulation ou changement de priorité d'un identifiant inexistant : erreur, code 1.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: bsms MUST conserver les SMS en file dans un stockage local durable, qui survit à
  l'arrêt du programme et au redémarrage de la machine.
- **FR-002**: La mise en file MUST se faire sans aucun accès Bluetooth, et renvoyer
  l'identifiant du SMS et son échéance. `send` reste un envoi immédiat (comportement
  inchangé) ; `send --queue` met le SMS en file au lieu de l'envoyer. La mise en file ne
  déclenche aucun envoi : seuls une passe ou le traitement continu envoient. Pour un SMS
  `urgent`, un message dédié (stderr, hors `--json`) le rappelle et indique la commande de
  traitement.
- **FR-003**: La mise en file MUST appliquer les validations de `send` (numéro, texte, limite de
  3 SMS, lecture depuis un pipe) ; un SMS invalide n'est jamais mis en file (code 2).
- **FR-004**: Chaque SMS MUST avoir une échéance : `--ttl` accepte une durée ou une date/heure
  absolue, défaut 24 h ; une échéance nulle ou passée est une erreur d'usage (code 2).
- **FR-005**: Un SMS dont l'échéance est passée MUST NOT être poussé au téléphone ; il passe à
  l'état « expiré ».
- **FR-006**: Chaque SMS MUST avoir une priorité parmi `low` (défaut), `high` et `urgent` ; une passe envoie
  les SMS par priorité décroissante, puis par date de mise en file croissante. L'ordre MUST
  être réévalué avant chaque SMS : un SMS mis en file ou repriorisé pendant une passe est pris
  en compte dès le SMS suivant (`urgent` = priorité absolue, sans préemption du transfert en
  cours).
- **FR-007**: Une passe de traitement MUST pousser les SMS en attente un par un au téléphone
  choisi (mêmes règles de choix que `send` : `--device`, `BSMS_DEVICE`, téléphone unique) et
  fixer leur état : accepté → « envoyé » ; refusé → « rejeté » ; résultat inconnu →
  « résultat inconnu » ; téléphone injoignable → reste « en attente » avec tentative et erreur
  enregistrées.
- **FR-008**: Les SMS « rejeté » et « résultat inconnu » MUST NOT être retentés
  automatiquement ; seuls les échecs survenus avant le transfert (connexion, session) le sont,
  jusqu'à l'échéance.
- **FR-009**: bsms MUST proposer un traitement continu de la file, qui attend les nouveaux SMS
  et le retour du téléphone, et s'arrête proprement sur interruption. Téléphone injoignable,
  il retente la connexion avec un délai croissant plafonné à 30 s. Il journalise chaque
  événement (envoyé, rejeté, résultat inconnu, expiré, échec de connexion, téléphone revenu,
  arrêt) : une ligne lisible horodatée sur stderr par défaut ; avec `--json`, un objet JSON par
  ligne sur stdout (horodatage, événement, identifiant, file, priorité, état, cause).
- **FR-010**: Plusieurs processus bsms MUST pouvoir utiliser la même file simultanément (mise
  en file, traitements, consultation) sans perte ni doublon : chaque SMS est poussé au plus une
  fois. Un seul transfert Bluetooth MUST avoir lieu à la fois sur la machine, tous processus
  confondus ; un `send` immédiat lancé pendant un transfert attend son tour (dans la limite de
  son délai) au lieu de transférer en parallèle.
- **FR-011**: L'utilisateur MUST pouvoir lister les SMS en attente (dans l'ordre d'envoi) et
  consulter l'historique des SMS terminés (filtre par état, limite), en texte ou en `--json`.
- **FR-012**: L'utilisateur MUST pouvoir annuler un SMS en attente et changer sa priorité ; ces
  actions sont refusées pour un SMS terminé ou en cours de transfert.
- **FR-013**: Le stockage de la file MUST n'être lisible que par l'utilisateur ; son
  emplacement par défaut est dans le dossier de configuration utilisateur et peut être changé
  par variable d'environnement. Les numéros et textes ne quittent jamais la machine, hors
  transfert au téléphone. Les SMS terminés sont purgés automatiquement après une durée de
  conservation configurable, 30 jours par défaut.
- **FR-014**: Les codes de sortie MUST rester ceux de bsms (0, 1, 2, 3) ; une passe qui laisse
  des SMS en attente (téléphone injoignable) se termine avec un code dédié, 4.
- **FR-015**: Les nouvelles commandes MUST suivre les conventions de bsms : `--json` (un objet
  sur stdout, erreurs comprises ; seule exception, le traitement continu, qui émet un objet par
  ligne, cf. FR-009), `--verbose`, couleurs sur terminal uniquement, `NO_COLOR`,
  options à n'importe quelle position.
- **FR-016**: Chaque SMS MUST appartenir à une file nommée. Pour l'instant, une seule file
  existe, `default`, utilisée implicitement par toutes les commandes ; son nom apparaît dans
  les sorties (texte et `--json`) pour que l'ajout futur d'autres files ne change ni les
  données existantes ni le format de sortie.
- **FR-017**: Les SMS terminés MUST être purgés automatiquement une fois leur durée de
  conservation écoulée (configurable, 30 jours par défaut) ; les SMS en attente ne sont
  jamais purgés.
- **FR-018**: L'utilisateur MUST pouvoir lister la DLQ, c'est-à-dire les SMS en état final
  rejeté, résultat inconnu ou expiré (vue de l'historique, pas une file séparée) : une ligne par
  SMS avec cause, tentatives, date de fin et rejeu éventuel, total par état, filtre par état,
  en texte ou en `--json`.
- **FR-019**: L'utilisateur MUST pouvoir rejouer un SMS de la DLQ : cela crée un nouveau SMS
  en attente (nouvel identifiant, même numéro et texte, priorité d'origine sauf `--priority`),
  soumis au TTL comme toute mise en file (défaut 24 h à partir du rejeu, `--ttl` possible) ;
  l'original reste inchangé et référence le rejeu. Rejouer un SMS hors DLQ est une erreur
  (code 1).

### Key Entities

- **File** : nom (`default` pour l'instant) ; regroupe des SMS. D'autres files nommées
  pourront être ajoutées plus tard.
- **SMS en file** : identifiant stable, file d'appartenance, numéro normalisé, texte, encodage et nombre de SMS
  estimés, priorité, date de mise en file, échéance, état, nombre de tentatives, dernière
  erreur, téléphone utilisé, date de fin, SMS d'origine (s'il s'agit d'un rejeu) et rejeu
  (s'il a été rejoué).
- **DLQ** : vue des SMS en état final rejeté, résultat inconnu ou expiré ; jamais rejoués
  automatiquement, rejouables explicitement ; purgés comme le reste de l'historique.
- **État** : en attente → en cours → envoyé | rejeté | résultat inconnu ; en attente → expiré |
  annulé. Les états envoyé, rejeté, résultat inconnu, expiré et annulé sont finaux.
- **Passe de traitement** : parcours des SMS en attente dans l'ordre d'envoi, avec un bilan
  (envoyés, rejetés, inconnus, expirés, encore en attente).

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Aucun SMS en file n'est perdu sur 100 SMS mis en file puis soumis à un arrêt
  brutal du programme ou à un redémarrage de la machine avant délivrance.
- **SC-002**: 100 % des SMS dont l'échéance est passée ne sont jamais envoyés.
- **SC-003**: Dans une passe, 100 % des SMS `urgent` partent avant les `high`, et les `high`
  avant les `low` ; un SMS `urgent` mis en file pendant une passe part au plus tard après
  le transfert en cours.
- **SC-004**: Avec 3 traitements de la file lancés simultanément sur 100 SMS, 0 doublon et 0
  perte.
- **SC-005**: La mise en file répond en moins d'une seconde, téléphone joignable ou non.
- **SC-006**: En traitement continu, un SMS en attente part moins d'une minute après le retour
  du téléphone à portée.
- **SC-007**: Un SMS au résultat inconnu n'est jamais renvoyé sans action explicite de
  l'utilisateur.

## Assumptions

- Modèle repris de hsms : file locale durable, passe ponctuelle et traitement continu,
  liste/historique/annulation/changement de priorité, TTL par défaut 24 h (durée ou date
  absolue), sortie `--json`. Contrairement à hsms, il n'y a ni environnements ni API distante,
  ni identifiant externe permettant de réconcilier un envoi interrompu : d'où l'état final
  « résultat inconnu » sans relance automatique.
- Les échecs de connexion au téléphone sont retentés à chaque passe (et, en traitement continu,
  avec un délai croissant plafonné à 30 s), sans limite autre que l'échéance.
- Le téléphone est choisi au moment de l'envoi, pas de la mise en file.
- Une seule file, `default`, par utilisateur et par machine, commune à tous les SMS et à tous
  les téléphones. Le choix d'une autre file (option, création, suppression) est hors
  périmètre pour l'instant, mais les données et sorties portent déjà le nom de la file. Partager la file entre
  machines ou via un disque réseau n'est pas supporté.
- Pas de dédoublonnage automatique des SMS identiques.
- Le service système (démarrage automatique du traitement continu) est documenté mais hors
  périmètre de l'outil.
- Linux uniquement, comme le reste de bsms.
