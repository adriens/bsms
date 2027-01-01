# Feature Specification: `bsms about` façon fastfetch (l'état de bsms d'un coup d'œil)

**Feature Branch**: `016-about-fastfetch`

**Created**: 2027-01-01

**Status**: Draft

**Input**: User description: « le about façon fast fetch ? ». Aujourd'hui, `bsms about` affiche
une carte statique et centrée : logo, slogan, build, dépôt, brew et docker. Elle ne dit rien de
l'état réel de l'installation : le système, le Bluetooth, le téléphone, la base, la file, les
SMS reçus, le service et le journal. L'idée est de reprendre la présentation de fastfetch, avec
le logo à gauche et une colonne `clé  valeur` à droite, pour voir en une commande et en moins
d'une seconde où en est bsms sur cette machine. Aucune commande ne donne aujourd'hui cet état
d'ensemble.

## Clarifications

### Session 2027-01-01

- Q: La présentation fastfetch remplace-t-elle la carte actuelle de `bsms about` ? → A: Oui : elle la remplace, sans nouvelle option ni commande ; les liens passent dans les lignes.
- Q: Garde-t-on l'animation avant la présentation ? → A: Oui, mais elle joue pendant la collecte des informations et s'arrête dès que tout est prêt, au plus ≈ 1 s au total.
- Q: Quel logo afficher à gauche ? → A: Un grand symbole Bluetooth en bleu Bluetooth (≈ 12 lignes, à la hauteur des lignes d'information), avec « bsms » en dégradé violet-rose en dessous.
- Q: La vue d'ensemble est-elle exposée hors de la CLI (API, console, tableau de bord) ? → A: Non : CLI seule (texte et `--json`) ; l'API et le tableau de bord gardent `/health`.
- Q: Affiche-t-on le niveau de batterie du téléphone ? → A: Oui, seulement si la pile Bluetooth le connaît déjà localement ; sinon la ligne ne le mentionne pas.
- Q: Affiche-t-on la batterie avec un dessin ? → A: Oui : une petite jauge de pile `▕████░▏╸` (5 cases de 20 %, verte, jaune sous 50 %, rouge sous 20 %) avant le pourcentage, sans emoji (largeur variable).
- Q: Affiche-t-on la licence ? → A: Oui : une ligne `licence` avant les liens, « AGPL-3.0-only · © adriens · sans garantie » (mentions légales de l'AGPL) ; le texte complet reste le fichier LICENSE du dépôt, sans nouvelle option ; `--json` ajoute `license`.
- Q: Présente-t-on les interfaces de bsms (CLI, TUI, API, web) ? → A: Oui : une ligne `interfaces` juste sous `bsms`, « cli · tui (console) · api + web (serve) », statique (l'état du service reste sur la ligne `service`) ; `--json` ajoute `interfaces` (`["cli","tui","api","web"]`).
- Q: Affiche-t-on les composants qui permettent de dialoguer en Bluetooth avec le téléphone ? → A: Oui, en un bloc de quatre lignes : `bluetooth` (BlueZ et adaptateur), `obex` (obexd actif, démarrable à la demande ou absent), `d-bus` (bus système et de session, démon et version) et `godbus` (version de la bibliothèque compilée dans bsms).

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Voir l'état de bsms d'un coup d'œil (Priority: P1)

L'utilisateur tape `bsms about`. À gauche s'affiche le logo bsms, à droite une colonne de lignes
`clé  valeur` :
- l'en-tête `utilisateur@machine` ;
- bsms (version, build) ;
- interfaces (CLI, TUI `bsms console`, API et web `bsms serve`) ;
- système (distribution, noyau) ;
- Bluetooth (pile, adaptateur, allumé ou non) ;
- téléphone (nom, connecté ou non, batterie si connue) ;
- base (emplacement, taille) ;
- file (en attente, en échec définitif) ;
- reçus (nombre, non lus, relève active ou non) ;
- service (`serve` en marche ou non, depuis quand) ;
- journal (nombre d'événements, dernier événement) ;
- licence (identifiant SPDX, auteur, sans garantie) ;
- liens (dépôt, brew, docker) ;
- une palette de couleurs.

Tout se lit localement, sans contacter le téléphone ni le réseau.

**Why this priority**: c'est la demande ; elle remplace la carte actuelle et sert de diagnostic
rapide, notamment pour un avis de compatibilité ou un ticket.

**Independent Test**: sur une machine avec un téléphone appairé et quelques SMS en file, lancer
`bsms about` : le logo et les lignes s'affichent côte à côte en moins d'une seconde, et chaque
valeur correspond à ce que donnent les commandes dédiées (`devices`, `queue list`, `inbox list`,
`events`).

**Acceptance Scenarios**:

1. **Given** un téléphone appairé et connecté, 3 SMS en attente et `serve` en marche, **When**
   l'utilisateur lance `bsms about`, **Then** les lignes téléphone, file et service indiquent
   respectivement le téléphone connecté, « 3 en attente » et « en marche » avec sa durée.
2. **Given** `serve` arrêté, **When** l'utilisateur lance `bsms about`, **Then** la ligne service
   indique « arrêté » et depuis quand, sans tenter de le démarrer.
3. **Given** la réception désactivée, **When** l'utilisateur lance `bsms about`, **Then** la ligne
   reçus indique que la relève est désactivée et comment l'activer.
4. **Given** un terminal de 80 colonnes, **When** l'utilisateur lance `bsms about`, **Then** aucune
   ligne ne dépasse 80 colonnes : les valeurs trop longues sont raccourcies.
5. **Given** un terminal interactif, **When** l'utilisateur lance `bsms about`, **Then**
   l'animation (bulle du PC vers le téléphone) joue pendant la collecte des informations et
   s'arrête dès qu'elles sont prêtes, puis la présentation s'affiche, le tout en moins d'une
   seconde ; une touche passe l'animation.

---

### User Story 2 - Toujours une réponse, même quand rien n'est prêt (Priority: P1)

Sur une machine neuve (pas de base, pas de téléphone appairé, Bluetooth éteint ou absent, pas de
pile Bluetooth), `bsms about` s'affiche quand même, rapidement. Chaque information indisponible
est marquée « — » ou accompagnée d'un court conseil, par exemple « aucun téléphone appairé :
voir bsms devices ». La commande réussit toujours (code 0).

**Why this priority**: une commande de diagnostic qui échoue quand quelque chose manque ne sert à
rien ; c'est précisément dans ces cas qu'on la lance.

**Independent Test**: lancer `bsms about` avec un dossier de configuration vide et sans service
Bluetooth : la présentation s'affiche en moins d'une seconde, le code de sortie est 0, et aucune
base n'a été créée.

**Acceptance Scenarios**:

1. **Given** aucune base, **When** l'utilisateur lance `bsms about`, **Then** les lignes base,
   file, reçus et journal indiquent « pas encore de base », et aucun fichier n'est créé.
2. **Given** le service Bluetooth absent ou qui ne répond pas, **When** l'utilisateur lance
   `bsms about`, **Then** la ligne Bluetooth indique qu'il est indisponible, et la commande rend
   la main en moins d'une seconde.
3. **Given** une base verrouillée par un envoi en cours, **When** l'utilisateur lance
   `bsms about`, **Then** la présentation s'affiche sans attendre la fin de l'envoi et sans le
   gêner.

---

### User Story 3 - Sortie pour les scripts et les tickets (Priority: P2)

Avec `--json`, `bsms about` renvoie toutes ces informations dans un objet structuré. Les champs
actuels de build restent inchangés, et une section par domaine s'y ajoute (système, Bluetooth,
téléphone, base, file, reçus, service, journal). Hors terminal (pipe, fichier), la sortie texte
est sans couleur ni animation, avec le logo et les lignes côte à côte, pour être collée telle
quelle dans un ticket.

**Why this priority**: utile pour l'outillage et pour les rapports de compatibilité (#43), mais
secondaire par rapport à l'affichage.

**Independent Test**: `bsms about --json` se valide comme JSON, et ses anciens champs gardent les
mêmes valeurs qu'avant. `bsms about | cat` ne contient aucune séquence d'échappement.

**Acceptance Scenarios**:

1. **Given** un script qui lit `version` dans `bsms about --json`, **When** il tourne après la mise
   à jour, **Then** il obtient la même valeur qu'avant.
2. **Given** une information indisponible, **When** on lit le JSON, **Then** la section concernée
   l'indique explicitement (absente ou marquée indisponible, avec la raison), sans valeur
   inventée.
3. **Given** `bsms about > fichier.txt`, **When** on ouvre le fichier, **Then** il ne contient ni
   couleur ni animation.

---

### User Story 4 - Confidentialité respectée (Priority: P2)

Avec `--mask` (ou `BSMS_MASK`), les informations personnelles sont masquées :
- le nom et l'adresse du téléphone ;
- le nom d'utilisateur et de la machine ;
- le chemin de la base sous le dossier personnel.

Sans `--mask`, `bsms about` n'affiche quand même jamais de numéro, de nom de contact ni de texte
de SMS : seulement des nombres.

**Why this priority**: la sortie est faite pour être partagée (capture, ticket), et le dépôt est
public.

**Independent Test**: lancer `bsms about --mask` : le nom et l'adresse du téléphone, l'utilisateur
et la machine n'apparaissent pas ; lancer sans `--mask` avec des SMS reçus : aucun numéro ni
texte n'apparaît.

**Acceptance Scenarios**:

1. **Given** `--mask`, **When** l'utilisateur lance `bsms about` puis `bsms about --json`, **Then**
   l'affichage masque ces informations, et le JSON les garde complètes, comme partout ailleurs
   (014).
2. **Given** des SMS reçus et des contacts, **When** l'utilisateur lance `bsms about`, **Then**
   seules des quantités apparaissent (par exemple « 12 reçus, 2 non lus »).

---

### Edge Cases

- Plusieurs téléphones appairés : afficher celui retenu par défaut (réglage ou `--device`), plus
  le nombre d'autres appareils compatibles.
- Base d'une ancienne version, pas encore migrée : l'afficher sans la migrer, avec la version de
  schéma et un conseil (« sera migrée au prochain usage »).
- Base de démo (`bsms demo`) : le signaler clairement (« démo »), comme le fait déjà la CLI.
- `serve` arrêté brutalement : un verrou de service peut rester. Seul un service réellement en
  marche est annoncé « en marche ».
- Terminal étroit (moins de 60 colonnes) : les lignes passent sous le logo au lieu d'être à côté,
  et le grand logo est remplacé par le logo compact actuel (4 lignes).
- `TERM=dumb` ou `NO_COLOR` : pas de couleur, ni de palette, ni d'animation.
- Journal vide ou base antérieure au journal (015) : la ligne journal indique « aucun événement ».
- Système sans information de distribution : afficher au moins le noyau et l'architecture.
- obexd absent (paquet non installé) ou pas de bus de session (SSH, service système) : la ligne
  `obex` le signale avec un conseil, car aucun envoi n'est alors possible.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: `bsms about` MUST afficher à gauche un grand symbole Bluetooth en bleu Bluetooth
  (≈ 12 lignes, à la hauteur des lignes d'information), avec « bsms » en dégradé violet-rose en
  dessous, et, à droite, une liste de lignes
  `clé  valeur` alignées, précédée d'un en-tête `utilisateur@machine` souligné.
- **FR-002**: Les lignes MUST couvrir, dans cet ordre :
  - bsms (version, commit, Go, plateforme) ;
  - interfaces (`cli · tui (console) · api + web (serve)`, toujours, même masqué) ;
  - système (distribution et version, noyau) ;
  - Bluetooth (pile et version, adaptateur, allumé ou éteint) ;
  - obex (obexd actif sur le bus de session, démarrable à la demande, ou absent : aucun envoi
    possible) ;
  - d-bus (bus système et bus de session joignables, démon et sa version) ;
  - godbus (version de la bibliothèque D-Bus compilée dans bsms) ;
  - téléphone (nom, connecté ou non, niveau de batterie s'il est déjà connu localement, nombre
    d'autres appareils compatibles) ;
  - base (emplacement, taille, version de schéma, démo le cas échéant) ;
  - file (en attente, en échec définitif) ;
  - reçus (total, non lus, relève activée ou non et son intervalle) ;
  - service (en marche depuis / arrêté depuis) ;
  - journal (nombre d'événements, dernier événement et son âge) ;
  - licence (`AGPL-3.0-only · © adriens · sans garantie`) ;
  - liens (dépôt, brew, docker) ;
  - puis une palette de couleurs du thème.
- **FR-003**: `bsms about` MUST NOT contacter le téléphone, ni ouvrir ou joindre un port réseau,
  ni démarrer `serve`, ni envoyer ou relever de SMS. Elle lit seulement l'état local : système,
  pile Bluetooth, base et verrous.
- **FR-004**: `bsms about` MUST NOT créer, migrer ni modifier la base ou la configuration. En
  l'absence de base, les lignes concernées l'indiquent.
- **FR-005**: `bsms about` MUST toujours se terminer avec le code 0, même si une information
  manque. Chaque information indisponible MUST être affichée « — » ou avec un court conseil en
  français indiquant quoi faire.
- **FR-006**: Chaque information MUST avoir un délai d'obtention borné, pour que la commande entière
  rende la main en moins d'une seconde, même si le Bluetooth ou la base ne répondent pas.
- **FR-007**: L'affichage MUST tenir dans la largeur du terminal (valeurs raccourcies avec « … »).
  Sous 60 colonnes, les lignes MUST passer sous le logo.
- **FR-008**: Sur un terminal interactif, l'animation existante MUST jouer pendant la collecte des
  informations et s'arrêter dès qu'elles sont prêtes (au plus ≈ 1 s au total, animation
  comprise). Une touche MUST la passer. Hors terminal, avec `TERM=dumb` ou avec `NO_COLOR`,
  la sortie MUST être sans animation ni couleur. Sans couleur, la palette est omise.
- **FR-009**: `bsms about --json` MUST conserver tous les champs actuels avec les mêmes noms et
  valeurs, et ajouter une section par domaine de FR-002. Une information indisponible MUST y être
  signalée explicitement, avec sa raison.
- **FR-010**: Avec `--mask`/`BSMS_MASK`, l'affichage MUST masquer le nom et l'adresse du téléphone,
  l'utilisateur, la machine et le chemin personnel de la base. Le JSON MUST rester complet,
  conformément à 014.
- **FR-011**: `bsms about` MUST NOT afficher de numéro de téléphone, de nom de contact ni de texte
  de SMS, même sans `--mask`.
- **FR-012**: Le service MUST être annoncé « en marche » seulement s'il l'est réellement. Un
  verrou laissé par un arrêt brutal MUST NOT suffire.
- **FR-013**: `bsms version` et sa sortie MUST rester inchangés.
- **FR-014**: L'aide de `bsms about` et le README MUST décrire les informations affichées et
  rappeler que la commande ne contacte ni le téléphone ni le réseau.

### Key Entities

- **Instantané** : l'état local lu en un passage. Il contient le build, le système, le Bluetooth
  (pile, adaptateur, obexd, D-Bus, godbus), le téléphone retenu, la base (emplacement, taille, schéma, démo), les
  compteurs de file, les compteurs de reçus, l'état du service et le résumé du journal. Chaque
  partie est disponible ou indisponible, avec une raison.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: `bsms about` rend la main en moins d'une seconde dans tous les cas, animation
  comprise, y compris sans Bluetooth, sans base ou pendant un envoi.
- **SC-002**: Sur une machine configurée, l'utilisateur identifie en une seule commande si le
  téléphone est connecté, combien de SMS attendent et si le service tourne, sans lancer d'autre
  commande.
- **SC-003**: Sur 100 % des configurations testées (machine neuve, sans Bluetooth, sans téléphone,
  base de démo, base ancienne), la commande s'affiche avec le code 0 et sans créer de fichier.
- **SC-004**: Aucune ligne ne dépasse la largeur du terminal, de 40 à 200 colonnes.
- **SC-005**: Les scripts existants qui lisent `bsms about --json` ou `bsms version` continuent de
  fonctionner sans modification.
- **SC-006**: Aucune sortie de `bsms about`, avec ou sans `--mask`, ne contient de numéro, de nom
  de contact ni de texte de SMS. Avec `--mask`, elle ne contient aucun nom ni aucune adresse de
  téléphone, ni l'utilisateur ou la machine.

## Assumptions

- La nouvelle présentation remplace la carte actuelle de `bsms about`. Aucune nouvelle commande ni
  option n'est ajoutée. La carte centrée actuelle disparaît, et ses liens (dépôt, brew, docker)
  passent dans les lignes.
- Le téléphone retenu est celui que prendrait `bsms send` sans `--device`. On utilise le réglage et
  les appareils compatibles déjà connus de la pile Bluetooth, sans balayage.
- « Connecté » reflète ce que la pile Bluetooth sait de l'appareil, sans établir de connexion.
  L'accès aux messages n'est pas vérifié : c'est le rôle de `bsms check`, que la ligne téléphone
  peut suggérer.
- L'état du service se déduit des informations locales (verrou de service effectivement tenu,
  derniers événements « démarré »/« arrêté » du journal 015), sans interroger son port HTTP.
- La base lue est celle qu'utiliserait la CLI (`BSMS_DB`, démo comprise).
- La palette reprend les couleurs du thème existant (violet, rose, bleu Bluetooth, vert, gris).
- Hors périmètre : la vue d'ensemble n'est exposée ni par l'API locale, ni dans la console, ni
  dans le tableau de bord ; seule la CLI (`bsms about`, `--json`) la fournit.
- Aucune nouvelle dépendance n'est nécessaire a priori ; le plan le confirmera.
