# Feature Specification: Tableau de bord façon Grafana

**Feature Branch**: `028-dashboard-grafana`

**Created**: 2027-01-02

**Status**: Draft

**Input**: User description: « mais d'abord le tdb ! ». Issue #80 : « Thème sombre par défaut (clair en option), grille de panneaux, sélecteur de période (15m/1h/6h/24h/7j) et de rafraîchissement, stats avec sparkline, séries temporelles avec info-bulle, jauge de file. SVG généré côté Go, sans dépendance. » Décisions déjà prises dans #80 : tableau de bord **natif**, servi par `bsms serve`, lisant les mêmes données que `/metrics` ; temps réel par le flux `/events/stream` (SSE) ; chaque carte dit sa période et son périmètre (« SMS reçus 1 » n'était pas clair).

## Contexte

- La 010 a livré `/dashboard` : sept cartes, un histogramme 24 h ou 7 jours, la file et les
  50 derniers événements, en thème clair ou sombre selon le navigateur, mis à jour sans recharger.
- Depuis, bsms expose `/metrics` (#81 : SMS finis, en file, en DLQ, reçus, sauvegardes, taille de
  la base), l'état du réseau dans `/health` (signal, batterie, itinérance) et un flux temps réel
  `/events/stream` (#141).
- L'utilisateur trouve la page actuelle peu lisible : les cartes ne disent ni leur période ni ce
  qu'elles comptent, et seules deux périodes (24 h, 7 jours) existent. Il veut une supervision
  « façon Grafana », dense et sombre, **sans installer Grafana**. Les intégrations Grafana et
  grafterm restent possibles par `/metrics`.

## Clarifications

### Session 2027-01-02

- Q: Quels panneaux ont une courbe d'historique en plus de la valeur actuelle ? → A: La file en attente a une courbe, calculée depuis l'historique des SMS (mise en file, fin), sans nouvelle donnée enregistrée ; le signal et la batterie restent en valeur actuelle.
- Q: Quelle forme pour la série temporelle d'activité ? → A: Courbes superposées, une par série (envoyés, échecs, expirés), avec un léger remplissage dessous, style Grafana.
- Q: Une rangée Meshtastic dès cette version ? → A: Non ; ses mesures puis sa rangée viendront dans une issue à part (#150).
- Q: Les panneaux Rejetés et Résultat inconnu passent-ils en alerte ? → A: Résultat inconnu en alerte dès qu'il vaut au moins 1 sur la période (à vérifier à la main, jamais relancé) ; les rejets restent neutres.
- Q: L'accueil et la page 404 adoptent-ils le nouveau thème ? → A: Oui : même style, même bascule sombre/clair, contenu inchangé.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Voir d'un coup d'œil si tout va bien (Priority: P1)

L'utilisateur ouvre `/dashboard`. Sur un fond sombre, une grille de panneaux montre en haut les
indicateurs clés. Chacun a un grand chiffre, sa période (« · 24 h »), une courbe miniature de
l'évolution et l'écart avec la période précédente : envoyés, rejetés, résultat inconnu, expirés,
reçus. Une jauge montre la file en attente et la DLQ, et un panneau l'état du téléphone (envoi,
signal, batterie). Une couleur d'alerte signale ce qui demande son attention.

**Why this priority**: c'est la raison d'être d'un tableau de bord. Aujourd'hui, l'utilisateur ne
comprend pas ce que compte « SMS reçus 1 ».

**Independent Test**: lancer `bsms demo`, ouvrir `/dashboard` et vérifier que chaque panneau
affiche sa valeur, sa période, son périmètre (infobulle) et sa courbe miniature, avec des décomptes
égaux à ceux du JSON et de l'API pour la même période, et des valeurs actuelles (file, DLQ)
égales à celles de `bsms queue` et de `/metrics`.

**Acceptance Scenarios**:

1. **Given** `serve` tourne, **When** l'utilisateur ouvre `/dashboard` avec les identifiants de
   l'API, **Then** la page s'affiche en thème sombre avec les panneaux d'indicateurs, chacun
   titré avec sa période (ex. « Reçus · 24 h »).
2. **Given** le pointeur survole le titre ou l'icône d'information d'un panneau, **When**
   l'infobulle s'ouvre, **Then** elle dit ce qui est compté et ce qui ne l'est pas (ex. « SMS
   relevés depuis le téléphone ; les SMS envoyés et ceux encore seulement sur le téléphone ne
   comptent pas »).
3. **Given** la réception est désactivée, **When** la page s'affiche, **Then** le panneau des
   reçus indique « réception désactivée » au lieu d'un zéro trompeur.
4. **Given** le téléphone est injoignable ou la DLQ n'est pas vide, **When** la page s'affiche,
   **Then** le panneau concerné passe en couleur d'alerte, avec la raison ou le délai avant le
   prochain essai.

---

### User Story 2 - Suivre l'activité dans le temps (Priority: P1)

L'utilisateur choisit une période parmi 15 min, 1 h, 6 h, 24 h et 7 jours. Une série
temporelle montre les envoyés, les échecs et les expirés, avec une graduation adaptée à la
période. Le survol d'un point affiche l'heure et les valeurs exactes.

**Why this priority**: comprendre un pic ou un creux demande l'historique. Les deux seules
périodes d'aujourd'hui sont trop grossières pour le suivi en direct.

**Independent Test**: en démo, basculer entre les six périodes. Le graphique, les chiffres et les
écarts changent, et l'adresse de la page garde la période choisie (un rechargement la conserve).

**Acceptance Scenarios**:

1. **Given** la période 1 h, **When** la page s'affiche, **Then** le graphique montre des
   intervalles d'une minute et les panneaux comptent la dernière heure, comparée à l'heure
   précédente.
2. **Given** le pointeur survole un intervalle, **When** l'infobulle s'ouvre, **Then** elle
   affiche le début de l'intervalle et le nombre d'envoyés, d'échecs et d'expirés.
3. **Given** aucune activité dans la période, **When** la page s'affiche, **Then** le graphique
   affiche « aucune activité sur la période » au lieu d'un cadre vide.

---

### User Story 3 - Regarder vivre l'envoi en direct (Priority: P2)

Tableau de bord ouvert, l'utilisateur voit les chiffres, la jauge de file et le fil d'événements
bouger au fil des envois, sans recharger la page. Un sélecteur de rafraîchissement (direct,
30 s, 1 min, arrêt) règle le rythme. Un voyant indique si le direct est connecté.

**Why this priority**: la supervision se fait en direct. Le flux temps réel existe déjà, il
manque son usage dans la page.

**Independent Test**: en démo, laisser la page ouverte une minute. Les événements apparaissent en
3 s au plus. Couper puis relancer `serve` : le voyant passe à « reconnexion », puis revient seul
et la page se remet à jour sans action.

**Acceptance Scenarios**:

1. **Given** le mode « direct », **When** un SMS est envoyé, rejeté ou mis en file, **Then** les
   chiffres, la jauge et le fil reflètent le changement en 3 s au plus.
2. **Given** le mode « arrêt », **When** des événements ont lieu, **Then** la page reste figée
   jusqu'au prochain choix ou rechargement.
3. **Given** `serve` s'arrête puis redémarre, **When** la connexion revient, **Then** la page se
   reconnecte seule, sans événement perdu ni doublon dans le fil.

---

### User Story 4 - Voir la santé de la machine bsms (Priority: P3)

Une rangée « Stockage » montre la taille de la base, le nombre de sauvegardes et leur volume, et
l'âge de la dernière sauvegarde. Elle passe en alerte si aucune sauvegarde n'a été faite depuis
plus de 48 h.

**Why this priority**: utile mais secondaire. Ces mesures existent déjà dans `/metrics`.

**Independent Test**: en démo, avec puis sans sauvegarde récente, vérifier les valeurs et l'alerte.

**Acceptance Scenarios**:

1. **Given** une sauvegarde de moins de 48 h, **When** la page s'affiche, **Then** la rangée
   affiche son âge (« il y a 3 h ») sans alerte.
2. **Given** aucune sauvegarde, **When** la page s'affiche, **Then** la rangée indique « aucune
   sauvegarde » en alerte, avec la commande à lancer (`bsms backup`).

---

### User Story 5 - Choisir un thème clair (Priority: P3)

Le thème sombre est celui par défaut. Un bouton bascule en clair, et ce choix est retenu par le
navigateur.

**Why this priority**: c'est du confort. Le sombre couvre le besoin principal.

**Independent Test**: basculer en clair, recharger : le thème clair est conservé. Vider les
données du site : retour au sombre.

**Acceptance Scenarios**:

1. **Given** première visite, **When** la page s'affiche, **Then** elle est en thème sombre.
2. **Given** l'utilisateur choisit le thème clair, **When** il recharge ou rouvre la page,
   **Then** elle s'affiche en clair.

---

### Edge Cases

- Période plus longue que l'historique (base neuve, première heure) : les intervalles sans donnée
  valent zéro et l'écart avec la période précédente affiche « — » au lieu d'un pourcentage faux.
- JavaScript désactivé : la page reste lisible et à jour au chargement, avec chiffres, graphiques
  et file. Seuls le direct, les infobulles interactives et la bascule de thème manquent.
- Flux temps réel coupé ou refusé : le voyant l'indique, et la page se replie sur un
  rafraîchissement périodique.
- Fenêtre étroite (téléphone, demi-écran) : la grille passe sur une colonne, sans défilement
  horizontal.
- Signal ou batterie inconnus (téléphone jamais lu, HFP indisponible) : le panneau affiche
  « inconnu » avec l'heure de la dernière lecture, jamais un zéro.
- Grands volumes (10 000 SMS et plus dans l'historique, rétention illimitée) : la page reste
  rapide (voir SC-004).
- Mode démo et affichage masqué (014) : le bandeau SIMULATION et le badge de masquage restent
  visibles dans le nouveau design.

## Requirements *(mandatory)*

### Functional Requirements

**Accès et périmètre (repris de la 010)**

- **FR-001**: Le tableau de bord MUST rester à `/dashboard`, protégé par les identifiants de
  l'API, en lecture seule (aucune action d'envoi, d'annulation, de rejeu ni de purge).
- **FR-002**: Les pages, fragments, réponses JSON et messages du flux utilisés par le tableau de
  bord MUST NOT contenir de numéro, d'alias, de nom de contact, de texte de SMS, d'identifiant
  fourni par un client, d'adresse Bluetooth ni de nom d'opérateur. Seul le numéro interne du SMS
  (`#12`) est affiché.
- **FR-003**: Toutes les ressources (styles, scripts, polices, images, graphiques) MUST être
  servies par bsms lui-même, sans aucun appel à une autre origine, ce qu'une politique de
  sécurité du contenu MUST garantir. Les ressources tierces embarquées MUST avoir leur licence et
  leur version.

**Disposition et thème**

- **FR-004**: La page MUST présenter une grille de panneaux regroupés en rangées titrées :
  « Envoi », « Activité », « File et événements », « Réception », « Téléphone », « Stockage ».
- **FR-005**: Le thème sombre MUST être celui par défaut. Un bouton MUST basculer entre sombre et
  clair, et le choix MUST être retenu par le navigateur. Le même thème et la même bascule MUST
  s'appliquer à toutes les pages web (accueil, 404), dont le contenu ne change pas.
- **FR-006**: La grille MUST s'adapter à la largeur : plusieurs colonnes sur grand écran, une
  seule colonne sous 700 px de large, sans défilement horizontal.

**Panneaux d'indicateurs**

- **FR-007**: Chaque panneau chiffré MUST afficher sa valeur, sa période dans son titre
  (« Envoyés · 24 h »), l'écart avec la période précédente de même durée (« — » quand cette
  période précède l'historique) et une courbe miniature de la valeur sur la période.
- **FR-008**: Chaque panneau MUST avoir une infobulle qui dit ce qui est compté et ce qui ne l'est
  pas. Le texte de chaque infobulle MUST figurer dans la spécification des panneaux du plan.
- **FR-009**: Les panneaux d'envoi MUST couvrir envoyés (acceptés par le téléphone, jamais
  « livrés »), rejetés, résultat inconnu et expirés, avec des décomptes identiques à ceux du
  JSON du tableau de bord et de l'API pour la même période, et cohérents avec `/metrics` (mêmes
  augmentations). « Résultat inconnu » MUST passer
  en alerte dès qu'il vaut au moins 1 sur la période, avec une infobulle qui invite à vérifier
  sur le téléphone. « Rejetés » reste neutre.
- **FR-010**: Une jauge MUST montrer les SMS en attente et ceux en DLQ, valeurs actuelles. Le
  panneau de la file MUST aussi montrer une courbe du nombre de SMS en attente sur la période,
  reconstituée depuis l'historique des SMS (mis en file avant l'instant, pas encore finis à cet
  instant). Il MUST passer en alerte quand la DLQ n'est pas vide.
- **FR-011**: Le panneau « Reçus » MUST compter les SMS arrivés sur le téléphone pendant la
  période et déjà relevés par bsms. Il MUST afficher « réception désactivée » quand la réception
  est coupée.
- **FR-012**: La rangée « Téléphone » MUST montrer l'état de l'envoi (actif, en pause, en attente,
  injoignable avec délai du prochain essai, désactivé), le signal sur 4 barres, la batterie en
  pourcentage, l'itinérance et l'heure de la dernière lecture. La batterie MUST passer en alerte
  sous le seuil `network.battery_low`, et une valeur inconnue MUST s'afficher « inconnu ».
- **FR-013**: La rangée « Stockage » MUST montrer la taille de la base, le nombre et le volume des
  sauvegardes, et l'âge de la dernière. Elle MUST passer en alerte sans sauvegarde depuis plus de
  48 h.

**Période et séries temporelles**

- **FR-014**: Un sélecteur MUST proposer les périodes 5 min, 15 min, 1 h, 6 h, 24 h (par
  défaut) et 7 jours. La période MUST figurer dans l'adresse de la page, pour être conservée au rechargement
  et partageable en favori.
- **FR-015**: Une série temporelle MUST montrer envoyés, échecs (rejetés et inconnus) et expirés
  en courbes superposées (une par série, chacune avec un léger remplissage dessous et une couleur
  propre, légende incluse), par intervalle : 1 s pour 5 min, 1 min pour 15 min et 1 h, 10 min pour 6 h, 1 h pour 24 h, 6 h pour
  7 jours. Les heures MUST être graduées dans le fuseau local de la machine.
- **FR-016**: Le survol (ou le focus clavier) d'un intervalle MUST afficher son début et ses
  valeurs exactes. Sans JavaScript, ces valeurs MUST rester disponibles en texte alternatif.

**Direct et rafraîchissement**

- **FR-017**: Un sélecteur MUST proposer « direct » (par défaut), 30 s, 1 min et « arrêt ». En
  direct, chiffres, jauge, état et fil d'événements MUST refléter un changement en 3 s au plus,
  et les compteurs et l'intervalle en cours MUST être recalculés chaque seconde (les métriques
  bougent à la seconde).
- **FR-018**: Un voyant MUST indiquer l'état du direct (connecté, reconnexion, arrêté). Après une
  coupure, la page MUST se reconnecter seule et reprendre sans doublon ni perte dans le fil.
- **FR-026**: Un bouton « Activer les notifications » MUST demander l'autorisation du
  navigateur ; une fois accordée (mémorisée dans le navigateur), les événements du flux MUST
  produire les mêmes notifications que la console et `serve` (SMS reçu, demande STOP, SMS en
  échec, téléphone déconnecté puis de retour, regroupées, nouveaux essais d'une même coupure
  silencieux), seulement quand l'onglet est caché, jamais avec le texte d'un SMS ni un numéro
  en clair. Refusée ou non prise en charge, le bouton le dit et rien d'autre ne change.
- **FR-019**: Sans direct possible (flux coupé ou JS absent), la page MUST continuer de se
  rafraîchir au rythme du mode choisi (chaque seconde en « direct »).

**File et événements (repris de la 010)**

- **FR-020**: La page MUST garder la file dans l'ordre d'envoi réel (100 premiers, avec le
  total) et les 50 derniers événements avec heure, niveau et cause, dans le nouveau style.

**Intégrations et documentation**

- **FR-021**: La page MUST offrir un lien vers la section « Supervision » du README, qui explique
  comment brancher Grafana, VictoriaMetrics ou grafterm sur `/metrics`.
- **FR-022**: La réponse JSON du tableau de bord (010) MUST accepter les nouvelles périodes, et
  ses champs existants MUST rester compatibles.
- **FR-023**: Le README MUST présenter le nouveau tableau de bord, ses panneaux avec leur
  périmètre, les périodes et le direct.
- **FR-024**: Tout l'historique affiché (envois finis, reçus, période précédente, courbe de la
  file) MUST être lu dans les vues de reporting, comme Rill, DuckDB et la skill, jamais dans
  les tables : mêmes chiffres partout. Les agrégats (décomptes, courbes, file par intervalle)
  MUST venir de vues d'agrégats ; le détail non agrégé et en direct (lignes de la file, journal
  récent, flux, JSON et API) MUST rester disponible, lu dans les vues de faits ou l'état
  courant, au grain de l'événement (une ligne par SMS ou événement, horodatage d'origine,
  ordre par `seq`), jamais arrondi à la minute. Les lectures d'une période MUST utiliser un index (pas de parcours complet des
  tables `sms` et `inbox`). Les agrégats restent à la minute : il n'y a pas de vue d'agrégat
  à la seconde. La série à la seconde (période 5 min) et les compteurs du direct MUST être
  calculés depuis `fact_message` (grain de l'événement, horodatage à la seconde), filtrée par
  index sur `at_utc`.
- **FR-025**: `GET /metrics` (#81) est l'API unique des métriques : le tableau de bord,
  le Collector OpenTelemetry (#140) et `bsms top` (#132) MUST en tirer les mêmes chiffres.
  `bsms top` MUST n'afficher que ce que renvoie `/metrics`, interrogé chaque seconde (débits
  = écarts de compteurs), sans lire la base. `/metrics` MUST donc exposer aussi l'état de
  l'envoi, le signal et la batterie montrés par la rangée Téléphone, jamais l'opérateur.

### Key Entities

- **Panneau**: titre, période, valeur, écart, courbe miniature, infobulle (périmètre), niveau
  (normal, alerte).
- **Rangée**: groupe titré de panneaux (Envoi, Activité, File et événements, Réception,
  Téléphone, Stockage).
- **Période**: durée affichée (5 min à 7 jours), taille d'intervalle, période précédente de
  comparaison.
- **Intervalle**: début, envoyés, échecs, expirés.
- **État du direct**: connecté, reconnexion, arrêté, repli périodique.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Un utilisateur dit en moins de 5 secondes si l'envoi fonctionne, combien de SMS
  attendent et si quelque chose est en alerte.
- **SC-002**: Pour chaque panneau, l'utilisateur peut dire ce qui est compté et sur quelle
  période, sans lire la documentation : titre et infobulle suffisent.
- **SC-003**: En direct, un envoi, un rejet ou une mise en file apparaît en 3 s au plus, et
  la série à la seconde le place dans la bonne seconde.
  Après un redémarrage de `serve`, la page se remet à jour seule en 30 s au plus.
- **SC-004**: La page s'affiche en moins de 1 s avec 100 000 SMS dans l'historique, quelle que
  soit la période.
- **SC-005**: Pour chaque période, les décomptes des panneaux égalent ceux du JSON du tableau de
  bord, de l'API et d'une requête SQL sur les vues (`fact_message` et `agg_message_minute` concordent, la série à la seconde égale un
  `GROUP BY at_utc` sur `fact_message` ; mêmes chiffres que Rill) ; sur un scénario de test, les compteurs de `/metrics` augmentent exactement
  des mêmes nombres ; les valeurs actuelles (en attente, DLQ) égalent `bsms queue` et `/metrics`.
  Vérifié automatiquement.
- **SC-006**: Aucune réponse ni message du flux ne contient de numéro, nom, alias, texte de SMS,
  adresse Bluetooth ou opérateur, vérifié automatiquement avec des données de test.
- **SC-007**: Machine déconnectée d'Internet, la page fonctionne entièrement, sans aucune requête
  vers une autre origine.
- **SC-008**: La page reste utilisable sur une fenêtre de 360 px de large, sans défilement
  horizontal.

## Assumptions

- Le tableau de bord natif remplace l'actuel à la même adresse. Pas de double version : la page
  d'accueil (010) et la 404 gardent leur contenu et prennent le nouveau thème (FR-005).
- Pas de bibliothèque de graphiques tierce : les graphiques sont produits par bsms, comme
  l'histogramme actuel (« pas d'usine à gaz »).
- Les mesures viennent du même jeu que `/metrics` (010 FR-017, #81), et les événements du même
  flux que `/events/stream`. Aucune nouvelle donnée n'est collectée.
- Le signal et la batterie ne sont pas historisés : leurs panneaux montrent la valeur actuelle,
  sans courbe. La courbe de la file est calculée depuis l'historique des SMS, sans nouvelle
  donnée enregistrée.
- Seuil d'alerte des sauvegardes : 48 h, soit deux sauvegardes quotidiennes manquées.
- Un seul utilisateur, quelques onglets au plus.

## Out of Scope

- Panneaux configurables ou déplaçables par l'utilisateur, tableaux de bord multiples.
- Rangée Meshtastic (état du lien, transferts, réponses) : elle viendra avec ses mesures dans
  `/metrics` (#150).
- Explorateur de journaux (#79), webhooks (#83), export OpenTelemetry (#140), `bsms top` (#132).
- Alertes envoyées (notifications, e-mail) : le tableau de bord ne fait qu'afficher.
