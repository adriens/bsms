# Feature Specification: Sauvegardes programmées et copie à chaque nouvelle version

**Feature Branch**: `029-scheduled-backup`

**Created**: 2027-01-02

**Status**: Draft

**Input**: User description: « pour la stratégie de backup de la bdd, voici une stratégie : via un paramètre de conf bsms, positionner un paramètre de type cron qui définit le schedule auquel le fichier sqlite sera sauvegardé. et par contre, à chaque déploiement de nouvelle version de bsms, faire une copie, ça, c'est incontournable » ; fréquence : « toutes les 3 heures, c'est une fréquence là ».

## Contexte

- `bsms backup` fait une copie cohérente de la base, même pendant un envoi, dans le dossier des
  sauvegardes (`~/.local/share/bsms/backups`). Seules les `backup.keep` dernières copies y sont
  gardées (10 par défaut, 0 = toutes). `bsms restore` remet une copie en place.
- Aujourd'hui, la seule copie automatique est faite **avant une mise à jour du schéma** de la
  base (#94). Une nouvelle version de bsms qui ne change pas le schéma ne fait aucune copie, et
  rien ne sauvegarde la base à intervalle régulier : le tableau de bord affiche souvent « aucune
  sauvegarde ».
- `/metrics` publie déjà la date de la dernière sauvegarde, leur nombre et leur taille ; le
  tableau de bord les affiche.

## Clarifications

### Session 2027-01-02

- Q: Combien de copies de version garder ? → A: Les 5 dernières ; les copies d'avant migration suivent la même règle, à part de `backup.keep`.
- Q: Faut-il relever le défaut de `backup.keep` ? → A: Oui, 56 copies, soit 7 jours avec une copie toutes les 3 heures.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Une copie à chaque nouvelle version, sans exception (Priority: P1)

L'utilisateur met bsms à jour (Homebrew, paquet, mise à jour automatique). La première fois que
la nouvelle version ouvre la base, avant d'y écrire quoi que ce soit, bsms fait une copie datée
qui porte le nom de la version précédente. Si la nouvelle version pose problème, l'utilisateur
revient à l'ancienne version et restaure cette copie : il retrouve sa base exactement telle
qu'elle était.

**Why this priority**: c'est l'exigence « incontournable » de l'utilisateur ; une mise à jour
est le moment où une base risque le plus d'être abîmée, et aujourd'hui seule une migration de
schéma déclenche une copie.

**Independent Test**: ouvrir une base avec une version A, puis avec une version B : une copie
nommée d'après A apparaît dans le dossier des sauvegardes, identique à la base avant
l'ouverture par B ; rouvrir avec B ne fait pas de nouvelle copie.

**Acceptance Scenarios**:

1. **Given** une base déjà utilisée par la version 0.42.0, **When** la version 0.43.0 l'ouvre
   pour la première fois (n'importe quelle commande), **Then** une copie marquée « avant
   0.43.0 » et « depuis 0.42.0 » est créée avant toute écriture, et la commande continue
   normalement.
2. **Given** cette copie faite, **When** la 0.43.0 rouvre la base, **Then** aucune nouvelle
   copie de version n'est faite.
3. **Given** un retour à la 0.42.0 (rétrogradation), **When** elle ouvre la base, **Then** une
   copie de version est aussi faite, puisque la version a changé.
4. **Given** une nouvelle version qui change aussi le schéma, **When** elle ouvre la base,
   **Then** une seule copie est faite, avant la migration, et elle vaut pour les deux.
5. **Given** la copie de version impossible (disque plein, dossier non inscriptible), **When**
   la nouvelle version ouvre la base, **Then** la commande s'arrête avec un message clair qui
   dit quoi faire, et la base n'a pas été modifiée.
6. **Given** une toute nouvelle base, une base de démo ou une version de développement sans
   numéro, **When** bsms l'ouvre, **Then** aucune copie de version n'est faite.

---

### User Story 2 - Des sauvegardes régulières, selon un calendrier réglable (Priority: P2)

Tant que `bsms serve` tourne, la base est sauvegardée automatiquement selon le calendrier
`backup.schedule`, toutes les 3 heures par défaut. L'utilisateur peut le changer avec une
expression cron classique (`bsms config set backup.schedule "0 2 * * *"` pour 2 h du matin) ou
le couper (`off`). Les anciennes copies sont supprimées par la rotation habituelle.

**Why this priority**: c'est la protection au quotidien contre la perte de données (panne de
disque, fausse manipulation) ; elle suppose que `serve` tourne, ce qui est le cas d'usage
normal.

**Independent Test**: régler un calendrier court, laisser tourner `serve` : une copie apparaît à
chaque créneau, l'événement correspondant est journalisé et `/metrics` avance la date de
dernière sauvegarde.

**Acceptance Scenarios**:

1. **Given** `serve` lancé avec le réglage par défaut, **When** 24 heures passent, **Then** 8
   copies programmées ont été faites, aux heures 0, 3, 6, 9, 12, 15, 18 et 21 (heure locale).
2. **Given** `backup.schedule` réglé à `0 2 * * *`, **When** `serve` tourne, **Then** une seule
   copie par jour est faite, à 2 h.
3. **Given** `backup.schedule` réglé à `off`, **When** `serve` tourne, **Then** aucune copie
   programmée n'est faite ; les copies de version restent faites.
4. **Given** une expression invalide (`bsms config set backup.schedule "toutes les 3h"`),
   **When** l'utilisateur la saisit, **Then** elle est refusée avec un message qui donne le
   format attendu et des exemples, et l'ancien réglage reste en place.
5. **Given** un changement de `backup.schedule` pendant que `serve` tourne, **When** le créneau
   suivant arrive, **Then** c'est le nouveau calendrier qui s'applique, sans redémarrage.

---

### User Story 3 - Rattraper une sauvegarde manquée (Priority: P3)

La machine était éteinte ou `serve` arrêté à l'heure prévue. Au démarrage de `serve`, si la
dernière sauvegarde est plus ancienne que le créneau qui aurait dû avoir lieu, bsms fait tout de
suite une copie de rattrapage, puis reprend le calendrier normal.

**Why this priority**: sur un portable souvent en veille, sans rattrapage, les créneaux
tomberaient régulièrement dans le vide.

**Independent Test**: arrêter `serve` pendant plus d'un intervalle, le relancer : une copie est
faite dans la minute, une seule, quel que soit le nombre de créneaux manqués.

**Acceptance Scenarios**:

1. **Given** une dernière sauvegarde faite il y a 10 h avec le calendrier par défaut, **When**
   `serve` démarre, **Then** une seule copie de rattrapage est faite aussitôt.
2. **Given** une dernière sauvegarde faite il y a 1 h, **When** `serve` démarre, **Then** aucune
   copie de rattrapage n'est faite ; la suivante suit le calendrier.
3. **Given** la machine qui sort de veille après un créneau manqué, **When** `serve` reprend,
   **Then** la copie manquée est rattrapée une fois.

---

### Edge Cases

- **Échec d'une copie programmée** (disque plein, dossier supprimé) : `serve` continue
  d'envoyer et de recevoir ; l'échec est journalisé comme événement d'erreur, visible dans le
  tableau de bord et les logs, et la copie est retentée au créneau suivant. Aucun fichier
  partiel ne reste.
- **Copie en cours pendant un envoi** : la copie reste cohérente et n'interrompt pas l'envoi.
- **Copie programmée et copie manuelle à la même seconde** : deux fichiers distincts, aucun
  n'écrase l'autre.
- **Deux processus bsms qui ouvrent la base en même temps après une mise à jour** : une seule
  copie de version est faite.
- **Rotation** : les copies de version et d'avant migration ne sont jamais supprimées par la
  rotation des copies programmées ; seules les 5 plus récentes d'entre elles sont gardées.
- **Changement d'heure (été/hiver) et fuseau** : le calendrier suit l'heure locale ; un créneau
  sauté ou doublé par le changement d'heure donne au plus une copie.
- **`serve` arrêté pendant une copie** : la copie inachevée est supprimée, la base n'est pas
  touchée.

## Requirements *(mandatory)*

### Functional Requirements

**Copie à chaque nouvelle version**

- **FR-001**: bsms MUST enregistrer dans la base la version de bsms qui l'a ouverte en dernier.
- **FR-002**: Quand une version différente de celle enregistrée ouvre une base existante, bsms
  MUST faire une copie datée dans le dossier des sauvegardes **avant toute écriture**, puis
  enregistrer la nouvelle version.
- **FR-003**: Le nom de cette copie MUST permettre de reconnaître qu'il s'agit d'une copie de
  version et de quelle version elle provient.
- **FR-004**: Si cette copie échoue, bsms MUST s'arrêter avec un message qui explique la cause et
  quoi faire, sans modifier la base.
- **FR-005**: Quand la nouvelle version change aussi le schéma, bsms MUST ne faire qu'une copie,
  avant la migration.
- **FR-006**: bsms MUST NOT faire de copie de version pour une nouvelle base, une base de démo ou
  une version de développement sans numéro.
- **FR-007**: Si plusieurs processus ouvrent la base en même temps après une mise à jour, bsms
  MUST ne faire qu'une seule copie de version.

**Sauvegardes programmées**

- **FR-008**: bsms MUST proposer le réglage `backup.schedule` : une expression cron à 5 champs
  (minute, heure, jour du mois, mois, jour de la semaine), les raccourcis `@hourly`, `@daily`,
  `@weekly`, ou `off`.
- **FR-009**: La valeur par défaut de `backup.schedule` MUST être toutes les 3 heures, à l'heure
  pile (`0 */3 * * *`).
- **FR-010**: `bsms config set backup.schedule` MUST refuser une expression invalide avec un
  message qui donne le format et des exemples.
- **FR-011**: Tant que `bsms serve` tourne, bsms MUST faire une copie à chaque créneau du
  calendrier, en heure locale, dans le dossier des sauvegardes, avec la rotation habituelle.
- **FR-012**: Un changement de `backup.schedule` MUST prendre effet au créneau suivant, sans
  redémarrer `serve`.
- **FR-013**: Les copies programmées MUST être reconnaissables à leur nom, comme les copies
  manuelles, de version et d'avant migration.
- **FR-014**: Une copie programmée qui échoue MUST NOT arrêter `serve` ; elle MUST être
  journalisée comme événement d'erreur, et la copie MUST être retentée au créneau suivant.
- **FR-015**: Chaque copie programmée réussie MUST être journalisée comme événement, avec sa
  taille.

**Rattrapage**

- **FR-016**: Au démarrage de `serve` et au réveil de la machine, si la dernière sauvegarde du
  dossier est antérieure au dernier créneau prévu, bsms MUST faire une seule copie de
  rattrapage.

**Rotation et visibilité**

- **FR-017**: La rotation `backup.keep` MUST NOT supprimer les copies de version ni les copies
  d'avant migration ; bsms MUST garder les 5 plus récentes de ces copies et supprimer les plus
  anciennes.
- **FR-020**: Le défaut de `backup.keep` MUST passer de 10 à 56 copies (7 jours avec le
  calendrier par défaut) ; une valeur déjà réglée par l'utilisateur MUST rester inchangée.
- **FR-018**: `bsms backup --help`, `bsms config` et la documentation MUST présenter
  `backup.schedule`, son défaut, `off`, le rattrapage et la copie de version.
- **FR-019**: `/metrics` et le tableau de bord MUST refléter les copies programmées et de
  version (date de la dernière sauvegarde, nombre, taille), sans nouvelle donnée personnelle.

### Key Entities

- **Copie de sauvegarde** : fichier daté dans le dossier des sauvegardes ; sa nature (manuelle,
  programmée, de version, d'avant migration) se lit dans son nom ; seules les copies manuelles
  et programmées sont soumises à `backup.keep` (56 par défaut) ; les copies de version et
  d'avant migration sont limitées aux 5 plus récentes.
- **Calendrier de sauvegarde** (`backup.schedule`) : réglage de bsms, expression cron, raccourci
  ou `off` ; défaut toutes les 3 heures.
- **Dernière version connue** : version de bsms qui a ouvert la base en dernier, gardée dans la
  base.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Après chaque changement de version de bsms, 100 % des bases existantes ont une
  copie faite avant la première écriture de la nouvelle version, et cette copie se restaure
  telle quelle.
- **SC-002**: Avec le réglage par défaut et `serve` lancé en continu, l'utilisateur ne perd
  jamais plus de 3 heures de données en restaurant la dernière copie.
- **SC-003**: Après un arrêt de `serve` de n'importe quelle durée, une copie à jour existe moins
  d'une minute après son redémarrage.
- **SC-004**: Une copie programmée ne retarde pas un envoi de SMS de plus de 2 secondes.
- **SC-005**: Un utilisateur règle un autre calendrier en une commande, et une saisie invalide
  lui indique comment la corriger sans chercher dans la doc.
- **SC-006**: Le tableau de bord n'affiche plus « aucune sauvegarde » après la première journée
  d'utilisation de `serve` avec le réglage par défaut.
- **SC-007**: Avec les réglages par défaut, l'utilisateur peut restaurer l'état de sa base de
  n'importe quel jour des 7 derniers jours, et de chacune des 5 dernières versions utilisées.

## Assumptions

- Les copies programmées ne sont faites que par `bsms serve`, le processus qui tourne en
  continu ; les autres commandes n'en font pas. Sans `serve`, seules les copies de version,
  d'avant migration et manuelles existent.
- Le rattrapage compare la date de la dernière copie du dossier des sauvegardes, quelle qu'en
  soit la nature, au dernier créneau prévu.
- La copie de version reprend le mécanisme de copie cohérente existant et le dossier des
  sauvegardes existant.
- « Version différente » compare les numéros de version exacts ; une version de développement
  sans numéro n'est ni enregistrée ni comparée.
- Avec le défaut de 56 copies, le dossier des sauvegardes occupe environ 56 fois la taille de
  la base (quelques Mo pour une base de plusieurs milliers de SMS).
- Aucun envoi de copie hors de la machine (cloud, NAS) : c'est le sujet de la réplication
  Litestream (#137).
