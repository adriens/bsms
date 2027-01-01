# Feature Specification: Assistant d'installation (`bsms setup`)

**Feature Branch**: `018-setup-wizard`

**Created**: 2027-01-01

**Status**: Draft

**Input**: User description: "Assistant d'installation (wizard) : guider pas à pas la mise en route
de bsms et intégrer l'appairage du téléphone pour ne plus passer par bluetoothctl, sans sudo
(périmètre B)."

## Clarifications

### Session 2027-01-01

- Q: Qui affiche et confirme le code d'appairage quand le bureau a déjà son gestionnaire Bluetooth ? → A: bsms devient temporairement le gestionnaire d'appairage principal pendant `bsms setup` (code dans le terminal) ; le gestionnaire du bureau reprend la main à la fin, même sur Ctrl+C.
- Q: L'assistant dépend-il du bureau ? → A: non : il doit fonctionner à l'identique sous KDE, GNOME, XFCE, tout autre bureau ou sans bureau, en parlant uniquement au service Bluetooth du système.
- Q: Que fait l'assistant après un setup réussi ? → A: il affiche le succès, suggère `bsms send` et `bsms inbox`, et, si l'unité utilisateur `bsms-serve.service` est installée, affiche la commande pour l'activer, sans l'activer ni proposer d'envoi de test.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Appairer un nouveau téléphone sans bluetoothctl (Priority: P1)

Un nouvel utilisateur vient d'installer bsms. Son téléphone n'a jamais été appairé avec le PC. Il
lance `bsms setup`. L'assistant allume le Bluetooth du PC s'il est éteint, lui demande de rendre le
téléphone visible, recherche les téléphones à proximité et affiche une liste numérotée. L'utilisateur
choisit le sien ; l'assistant lance l'appairage, affiche le code à confirmer et demande de vérifier
que le même code apparaît sur le téléphone. Une fois l'appairage accepté des deux côtés, l'assistant
marque le téléphone comme appareil de confiance et le connecte.

**Why this priority**: l'appairage avec `bluetoothctl` (une dizaine de commandes, une adresse à
recopier) est l'étape où les nouveaux utilisateurs bloquent. C'est la valeur principale de
l'assistant.

**Independent Test**: avec un téléphone simulé visible et non appairé, lancer `bsms setup` dans un
terminal, choisir le téléphone, confirmer le code : le téléphone simulé est appairé, de confiance et
connecté, sans aucune commande `bluetoothctl`.

**Acceptance Scenarios**:

1. **Given** un PC au Bluetooth éteint et aucun téléphone appairé, **When** l'utilisateur lance
   `bsms setup`, **Then** l'assistant allume le Bluetooth du PC, l'annonce, puis passe à la
   recherche.
2. **Given** la recherche en cours et deux téléphones visibles à proximité, **When** la recherche se
   termine, **Then** l'assistant affiche une liste numérotée des téléphones (nom et adresse, masquée
   selon le mode masqué) et demande un numéro ; les appareils qui ne sont pas des téléphones
   (casques, montres, enceintes…) ne sont pas proposés.
3. **Given** un téléphone choisi, **When** l'appairage demande une confirmation de code, **Then**
   l'assistant affiche le code à six chiffres et demande « Le même code s'affiche-t-il sur le
   téléphone ? » ; « oui » accepte, toute autre réponse refuse et annule l'appairage.
4. **Given** l'appairage accepté sur le PC et sur le téléphone, **When** il aboutit, **Then** le
   téléphone est marqué de confiance, connecté, et l'assistant passe à l'étape d'accès aux messages
   (User Story 2).
5. **Given** aucun téléphone trouvé à la fin de la recherche, **When** l'utilisateur répond à la
   proposition de relancer, **Then** « oui » relance une recherche et « non » termine avec les
   conseils pour rendre le téléphone visible.

---

### User Story 2 - Vérifier et obtenir l'accès aux messages (Priority: P1)

Une fois le téléphone appairé (par l'assistant ou déjà auparavant), l'assistant vérifie chaque
condition nécessaire à bsms, dans l'ordre, et s'arrête sur la première qui manque. Il explique alors
exactement quoi faire (par exemple : « sur le téléphone, Réglages → Bluetooth → ⚙ à côté du PC →
activer Accès aux messages »), attend que l'utilisateur appuie sur Entrée, puis revérifie. Il termine
par un test d'accès aux messages, qui déclenche la demande d'autorisation sur le téléphone, et
annonce le succès avec la prochaine commande à essayer.

**Why this priority**: sans l'accès aux messages, l'appairage seul ne sert à rien ; c'est la
seconde moitié indispensable d'une installation réussie.

**Independent Test**: avec un téléphone simulé appairé dont l'accès aux messages est d'abord refusé,
puis autorisé après Entrée, `bsms setup` affiche la consigne d'autorisation, revérifie après Entrée
et termine en succès.

**Acceptance Scenarios**:

1. **Given** le service Bluetooth du système arrêté, **When** l'assistant vérifie les prérequis,
   **Then** il affiche la commande à lancer (`sudo systemctl enable --now bluetooth`), sans la
   lancer lui-même, et propose de revérifier après Entrée.
2. **Given** le service de transfert d'objets Bluetooth (obexd) absent, **When** l'assistant vérifie
   les prérequis, **Then** il indique le paquet à installer selon la distribution détectée (table du
   README), sans l'installer.
3. **Given** un téléphone appairé qui n'annonce pas l'accès aux messages, **When** l'assistant le
   détecte, **Then** il explique d'activer l'option sur le téléphone et propose de supprimer
   l'appairage puis d'appairer à nouveau (après confirmation explicite).
4. **Given** un téléphone appairé et connecté, **When** le test d'accès aux messages est refusé ou
   expire, **Then** l'assistant explique d'accepter la demande affichée sur le téléphone (ou
   d'activer l'option dans ses réglages) et propose de réessayer après Entrée.
5. **Given** toutes les conditions remplies, **When** le test d'accès réussit, **Then** l'assistant
   affiche un succès (téléphone, dossiers de messages vus), suggère `bsms send` et `bsms inbox`, et
   affiche la commande d'activation de `bsms-serve` si ce service est installé.

---

### User Story 3 - Reprendre une installation déjà faite ou partielle (Priority: P2)

Un utilisateur dont le téléphone est déjà appairé, ou qui relance l'assistant après une installation
interrompue, lance `bsms setup`. L'assistant ne refait pas ce qui est déjà en place : il saute la
recherche et l'appairage et vérifie directement les conditions restantes.

**Why this priority**: l'assistant doit pouvoir servir de « réparateur » sans risquer de casser une
installation qui fonctionne.

**Independent Test**: avec un téléphone simulé déjà appairé, de confiance et autorisé, `bsms setup`
termine en succès sans lancer de recherche ni d'appairage.

**Acceptance Scenarios**:

1. **Given** un seul téléphone compatible déjà appairé, **When** l'utilisateur lance `bsms setup`,
   **Then** l'assistant l'annonce, propose de le garder (oui par défaut) ou d'en appairer un autre,
   puis passe aux vérifications.
2. **Given** plusieurs téléphones compatibles appairés, **When** l'utilisateur lance `bsms setup`,
   **Then** l'assistant affiche la liste numérotée et une entrée « appairer un nouveau téléphone ».
3. **Given** un téléphone appairé mais pas de confiance ou déconnecté, **When** l'assistant le
   vérifie, **Then** il le marque de confiance et le connecte, en l'annonçant.
4. **Given** plusieurs téléphones compatibles appairés à la fin de l'assistant, **When** il termine
   en succès, **Then** il indique comment désigner le téléphone par défaut (`BSMS_DEVICE`).

---

### User Story 4 - Diagnostic sans terminal (Priority: P3)

Dans un script ou une session sans terminal, `bsms setup` ne pose aucune question et ne modifie rien :
il affiche l'état de chaque condition (OK, manquante avec la consigne, non vérifiée) et se termine
avec un code indiquant si l'installation est complète.

**Why this priority**: utile pour le support et l'automatisation, mais secondaire par rapport au
parcours interactif.

**Independent Test**: stdin redirigé depuis `/dev/null`, téléphone simulé sans accès aux messages :
la sortie liste les conditions, aucune recherche ni appairage n'a lieu, le code de sortie est 1.

**Acceptance Scenarios**:

1. **Given** une session sans terminal et une installation complète, **When** `bsms setup` est lancé,
   **Then** toutes les conditions sont OK et le code de sortie est 0.
2. **Given** une session sans terminal et une condition manquante, **When** `bsms setup` est lancé,
   **Then** la première condition manquante est signalée avec sa consigne, les suivantes sont
   « non vérifiées », et le code de sortie est 1.
3. **Given** l'option `--json`, **When** `bsms setup` est lancé sans terminal, **Then** le même état
   est produit en JSON (une entrée par condition : nom, résultat, consigne).

---

### Edge Cases

- **Ctrl+C ou fin d'entrée** à n'importe quelle question : l'assistant s'arrête proprement, arrête
  la recherche si elle tourne, annule un appairage en cours, et termine avec le code 1.
- **Pas d'adaptateur Bluetooth** sur le PC : l'assistant le signale et termine (code 1) ; rien à
  proposer d'autre.
- **Adaptateur bloqué** (interrupteur matériel ou blocage logiciel) : l'allumage échoue ; l'assistant
  affiche la consigne de déblocage et propose de revérifier.
- **Appairage refusé ou expiré** côté téléphone, ou code différent : l'appairage est annulé, aucun
  appareil à moitié appairé n'est laissé ; l'assistant propose de réessayer.
- **Téléphone demandant un code PIN** plutôt qu'une confirmation : l'assistant affiche le code que
  l'utilisateur doit saisir sur le téléphone, ou demande celui affiché par le téléphone, selon ce que
  l'appairage exige.
- **Même téléphone visible sous plusieurs noms** ou sans nom : un appareil sans nom est affiché
  « (sans nom) » avec son adresse.
- **Nombreux appareils à proximité** : seuls les téléphones sont listés ; si aucun appareil n'indique
  son type, les appareils sans type sont listés après les téléphones.
- **Gestionnaire Bluetooth du bureau actif** (KDE, GNOME, XFCE/blueman…) : le code d'appairage
  s'affiche dans le terminal, pas dans une fenêtre du bureau ; après l'assistant, le gestionnaire du
  bureau gère à nouveau les appairages.
- **Aucun bureau** (serveur, Raspberry Pi, SSH) ni gestionnaire Bluetooth : l'assistant fonctionne à
  l'identique ; il est le seul gestionnaire d'appairage le temps de l'exécution.
- **Base en mode démo** : l'assistant refuse, comme `bsms compat` (code 1), car il contacterait un
  vrai téléphone.
- **Autre transfert en cours** (file en cours d'envoi, `bsms serve`) : le test d'accès attend ou
  échoue comme `bsms check` ; l'assistant l'explique et propose de réessayer.
- **Réponse invalide** à une question numérotée : l'assistant redemande, sans quitter.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: Le système MUST fournir une commande `bsms setup` qui enchaîne, dans l'ordre : vérifier
  les prérequis du PC (service Bluetooth, service de transfert d'objets, adaptateur présent et
  allumé), choisir ou appairer un téléphone, s'assurer qu'il est de confiance et connecté, vérifier
  qu'il annonce l'accès aux messages, puis tester l'accès aux messages.
- **FR-002**: Le système MUST s'arrêter sur la première condition non remplie, afficher une consigne
  précise en français pour la remplir, et proposer de revérifier après Entrée ou d'abandonner.
- **FR-003**: Le système MUST NOT exécuter de commande avec élévation de privilèges ni installer de
  paquet ; les consignes qui en demandent affichent la commande à lancer.
- **FR-004**: Le système MUST pouvoir allumer l'adaptateur Bluetooth du PC quand il est éteint, en
  l'annonçant.
- **FR-005**: Le système MUST pouvoir rechercher les appareils visibles pendant une durée bornée
  (30 s par défaut, réglable), arrêter la recherche dès qu'un choix est possible ou à la fin, et
  toujours l'arrêter en quittant, y compris sur Ctrl+C ou erreur.
- **FR-006**: Le système MUST proposer une liste numérotée ne contenant que les téléphones (les
  appareils d'autre type étant exclus), avec leur nom (ou « (sans nom) ») et leur adresse affichée
  selon le mode masqué ; la liste MUST se mettre à jour pendant la recherche.
- **FR-007**: Le système MUST appairer le téléphone choisi en affichant le code à vérifier et en
  demandant une confirmation explicite ; seule une réponse « o »/« oui » accepte.
- **FR-007a**: Pendant `bsms setup`, le système MUST devenir le gestionnaire d'appairage principal du
  PC, même si le bureau (KDE, GNOME…) en a déjà un, afin que toute demande de code s'affiche dans le
  terminal ; il MUST rendre la main au gestionnaire précédent en quittant, y compris sur Ctrl+C ou
  erreur.
- **FR-007b**: L'assistant MUST être indépendant de l'environnement de bureau : il MUST fonctionner
  de la même façon sous KDE, GNOME, XFCE ou tout autre bureau, et sans bureau ; il MUST NOT dépendre
  d'un outil ou d'une fenêtre du bureau (gestionnaire Bluetooth, notifications, `bluetoothctl`) et
  parle uniquement au service Bluetooth du système.
- **FR-008**: En cas d'échec, de refus ou d'abandon de l'appairage, le système MUST annuler
  l'appairage en cours et ne laisser aucun appareil partiellement appairé.
- **FR-009**: Après appairage, ou pour un téléphone déjà appairé, le système MUST le marquer de
  confiance et le connecter s'il ne l'est pas, en l'annonçant.
- **FR-010**: Le système MUST NOT supprimer un appairage existant sans confirmation explicite de
  l'utilisateur, et seulement pour le téléphone choisi.
- **FR-011**: Le test d'accès aux messages MUST être le même que celui de `bsms check` (lecture de la
  liste des dossiers) et MUST NOT envoyer de SMS ni modifier de message.
- **FR-012**: En cas de succès, le système MUST afficher le téléphone retenu, les dossiers vus et les
  prochaines commandes (`bsms send`, `bsms inbox`) ; s'il y a plusieurs téléphones compatibles, il
  MUST indiquer comment désigner le téléphone par défaut. Si l'unité utilisateur
  `bsms-serve.service` est installée, il MUST afficher la commande pour l'activer
  (`systemctl --user enable --now bsms-serve`), sans l'exécuter ; il MUST NOT proposer d'envoi de
  SMS de test.
- **FR-013**: Si un téléphone est déjà appairé, le système MUST proposer de le garder (choix par
  défaut) plutôt que de relancer une recherche ; `--device` désigne directement le téléphone.
- **FR-014**: Sans terminal (stdin ou sortie d'erreur non interactifs), le système MUST NOT poser de
  question, rechercher, appairer, allumer l'adaptateur ni modifier la configuration Bluetooth : il
  affiche l'état de chaque condition (OK, manquante avec consigne, non vérifiée) et termine.
- **FR-015**: Le système MUST accepter `--json` pour produire l'état des conditions en JSON (nom,
  résultat, consigne) ; en mode interactif, les questions vont sur la sortie d'erreur et le résultat
  final sur la sortie standard.
- **FR-016**: Codes de sortie : 0 si toutes les conditions sont remplies à la fin, 1 sinon (y compris
  abandon, Ctrl+C, absence d'adaptateur, base en mode démo), 2 pour une erreur d'usage.
- **FR-017**: Les noms et adresses des appareils à proximité (y compris ceux d'autres personnes)
  MUST être affichés uniquement à l'écran pendant le choix ; ils MUST NOT apparaître dans les étapes
  `--verbose`, le journal d'événements ni aucun fichier.
- **FR-018**: Le système MUST refuser de s'exécuter sur une base en mode démo (code 1), avec le même
  message que les autres commandes qui contactent un vrai téléphone.
- **FR-019**: Le README MUST présenter `bsms setup` comme la méthode recommandée dans « Appairer le
  téléphone », la procédure manuelle restant documentée comme alternative.

### Key Entities

- **Condition d'installation** : une étape vérifiable (nom, résultat : OK / manquante / non
  vérifiée, consigne à afficher si manquante, action automatique possible ou non).
- **Appareil trouvé** : un appareil visible pendant la recherche (adresse, nom éventuel, type,
  compatible accès aux messages ou inconnu) ; n'existe que le temps de l'assistant.
- **Téléphone retenu** : le téléphone choisi ou appairé, sur lequel portent les dernières
  vérifications.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Sur un PC où bsms et ses paquets sont installés, un utilisateur appaire un téléphone
  neuf et obtient un test d'accès réussi en moins de 3 minutes, sans ouvrir `bluetoothctl` ni lire
  le README.
- **SC-002**: Pour chacune des conditions, une condition manquante produit une consigne qui permet
  à l'utilisateur de la remplir sans chercher ailleurs (vérifié par un test par condition).
- **SC-003**: Relancer `bsms setup` sur une installation complète termine en succès en moins de
  15 secondes, sans recherche ni appairage.
- **SC-004**: Aucun nom ni adresse d'appareil voisin n'est écrit dans un journal ou un fichier
  (vérifié par test).
- **SC-005**: Dans 100 % des cas d'abandon (Ctrl+C, refus, expiration), la recherche est arrêtée et
  aucun appairage partiel ne subsiste (vérifié par test).
- **SC-006**: Le parcours complet est identique avec ou sans gestionnaire Bluetooth de bureau
  préexistant (vérifié par test des deux cas) ; aucun bureau particulier n'est requis.

## Assumptions

- Les paquets `.deb`/`.rpm` installent déjà BlueZ et obexd ; l'assistant n'installe rien et ne
  demande jamais `sudo` lui-même (périmètre B choisi par l'utilisateur).
- Le nom de commande est `bsms setup` ; le téléphone par défaut reste désigné par `--device` ou
  `BSMS_DEVICE`, sans nouveau fichier de configuration.
- Le type « téléphone » est déduit de la classe d'appareil annoncée en Bluetooth ; un appareil sans
  classe est traité comme « type inconnu ».
- Le test d'accès aux messages réutilise le comportement de `bsms check` ; le verrou de transfert
  s'applique de la même façon.
- L'assistant ne touche pas à la base de données de bsms (ni file, ni carnet), hormis la détection
  du mode démo en lecture seule.
- Les tests automatiques simulent le Bluetooth (recherche, appairage, confirmation du code) et ne
  contactent aucun appareil réel (principe IV).
- Les consignes propres à chaque distribution (paquet obexd) reprennent la table du README.
