# Feature Specification: Répondre par SMS depuis le réseau Meshtastic

**Feature Branch**: `027-mesh-reply`

**Created**: 2027-01-02

**Status**: Draft

**Input**: User description: « maintenant j'aimerais attaquer le chemin inverse : je vais répondre via Meshtastic pour que ça se transforme en SMS ». Suite de la 025 (SMS → mesh, v0.29.0) : un message écrit dans l'appli Meshtastic, hors réseau mobile, devient un SMS envoyé par le téléphone relié à bsms. Contrainte forte de l'utilisateur : « je ne veux pas que n'importe qui envoie n'importe quoi depuis le numéro de téléphone qui est celui de mon tel et qui sert de passerelle Bluetooth de bsms ».

## Contexte

- Depuis la 025, un proche autorisé écrit `mesh:famille Tu es bien arrivé ?` au numéro du téléphone de bsms, et le message arrive sur le canal `famille`. L'utilisateur, hors réseau mobile, le lit dans l'appli Meshtastic, reliée à son propre nœud radio.
- Il veut maintenant **répondre depuis l'appli Meshtastic** : sa réponse voyage par radio jusqu'au nœud de bsms, qui la fait partir en SMS depuis le téléphone relié à bsms, c'est-à-dire **depuis le numéro de l'utilisateur**.
- **Sécurité** : sur un canal, même privé, tout nœud qui a la clé peut écrire et se faire passer pour un autre nœud, car l'émetteur n'y est pas authentifié. Seuls les **messages directs** chiffrés par clé publique (firmware Meshtastic 2.5 et plus) prouvent l'émetteur : ils sont chiffrés pour le nœud de bsms et signés par la clé privée de l'émetteur. La 027 n'accepte donc **que des messages directs venant de nœuds de confiance**, dont bsms a retenu la clé publique. Les canaux ne font jamais partir de SMS.
- Pour que « répondre » reste naturel, bsms peut aussi transférer un SMS **en message direct** aux nœuds de confiance : l'utilisateur répond alors dans cette conversation directe.

## Clarifications

### Session 2027-01-02

- Q: Qui peut faire partir un SMS depuis le mesh ? → A: Uniquement les messages directs (chiffrés par clé publique) venant des nœuds de confiance de l'utilisateur, dont bsms retient la clé publique ; aucun message de canal ne produit de SMS, même sur un canal privé (l'émetteur y est usurpable). Pas de code secret en plus.
- Q: Comment répondre naturellement si les canaux sont exclus ? → A: bsms transfère aussi les SMS en message direct aux nœuds de confiance ; répondre dans cette conversation directe vise l'expéditeur du SMS.
- Q: Connexion au nœud pendant `serve` : permanente ou périodique ? → A: Permanente, uniquement au nœud de bsms (`mesh.node`, celui de la maison), pendant que `bsms serve` tourne avec les réponses actives. bsms ne se connecte jamais aux nœuds de confiance (le nœud de poche de l'utilisateur reste à son appli). Amendement de la constitution (principe I, 1.5.0) : connexion sortante permanente permise dans ce cas, toujours sans écoute de port.
- Q: Quels SMS sont transférés en message direct ? → A: Un nouveau préfixe `mesh:` sans canal (`mesh: Tu es bien arrivé ?`) : transfert en direct aux nœuds de confiance seulement. `mesh:<canal>` reste le transfert sur un canal de la 025, inchangé.
- Q: Préfixe pour écrire à un contact : `sms:paul` ou `bsms:paul` ? → A: `sms:paul`, symétrique de `mesh:` (le préfixe dit où va le message) ; `bsms:` reste libre pour d'éventuelles commandes futures.
- Q: Quels accusés ? → A: Trois niveaux : l'accusé radio natif du message direct (le nœud de la maison l'a reçu), une réaction emoji sur le message de l'utilisateur (⏳ en file, ✅ accepté par le téléphone), et un texte court seulement en cas de refus ou d'échec, avec la cause. Les accusés passent avant la file mesh et hors de son plafond horaire.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Recevoir un SMS en direct et y répondre (Priority: P1)

L'utilisateur a déclaré son nœud de poche comme nœud de confiance. Maman envoie le SMS `mesh: Tu es bien arrivé ?` au téléphone de bsms. bsms le transfère **en message direct** au nœud de l'utilisateur : `Maman : Tu es bien arrivé ?`. Dans l'appli Meshtastic, l'utilisateur **répond à ce message** dans la conversation directe : « Oui, tout va bien ». bsms vérifie que la réponse vient bien de son nœud (clé publique), retrouve Maman et lui envoie le SMS « Oui, tout va bien ».

**Why this priority**: c'est le besoin exprimé (répondre à ce qu'on vient de lire), avec le destinataire déduit sans rien taper et un émetteur prouvé.

**Independent Test**: sur le banc sans matériel, le nœud B (celui de l'appli) est déclaré de confiance. Un SMS fictif `mesh: Tu es bien arrivé ?` de `Maman` est transféré en direct à B. Depuis l'appli, on répond : un SMS vers le numéro fictif de Maman est mis dans la file SMS (téléphone simulé en test, aucun SMS réel), et la réaction ⏳ apparaît sur la réponse.

**Acceptance Scenarios**:

1. **Given** un SMS de Maman transféré en direct au nœud de confiance, **When** l'utilisateur y répond dans l'appli, **Then** un SMS « Oui, tout va bien » est mis en file vers Maman et envoyé dès que possible, et le journal relie la réponse au SMS d'origine.
2. **Given** une réponse à un morceau `2/3` d'un message transféré, **When** elle arrive, **Then** elle vise le même contact que le message entier.
3. **Given** une réponse à un message que bsms n'a pas envoyé, ou trop ancien, **When** elle arrive, **Then** aucun SMS ne part, un avertissement est journalisé et l'accusé dit pourquoi.
4. **Given** une réponse acceptée par bsms, **When** le SMS est mis en file puis accepté par le téléphone, **Then** l'appli montre sur le message de l'utilisateur l'accusé radio, puis la réaction ⏳, puis ✅ ; si le SMS échoue ou reste au résultat inconnu, la réaction devient ❌ et un texte court donne la cause (`✗ SMS à Maman : résultat inconnu, vérifier avant de renvoyer`).
5. **Given** la même réponse reçue deux fois, **When** la seconde arrive, **Then** aucun second SMS ne part.
6. **Given** un contact sans droit au direct, ou aucun nœud de confiance, **When** il envoie `mesh: …`, **Then** rien n'est transféré et un avertissement dit pourquoi ; aucun SMS de réponse ne lui est envoyé.

---

### User Story 2 - Écrire un SMS à un contact depuis le mesh (Priority: P2)

Sans message auquel répondre, l'utilisateur écrit en direct au nœud de bsms : `sms:paul J'arrive vers 18 h`. bsms retrouve le contact `paul` et lui envoie « J'arrive vers 18 h ».

**Why this priority**: utile pour lancer une conversation ; le destinataire se tape à la main, d'où des règles strictes de résolution.

**Independent Test**: sur le banc, `sms:paul Test` envoyé en direct depuis le nœud de confiance : un SMS vers le numéro fictif de Paul est mis en file. `sms:inconnu Test`, `sms:+687000001 Test` et `sms:@famille Test` ne produisent aucun SMS.

**Acceptance Scenarios**:

1. **Given** un contact `paul` avec un numéro, **When** `sms:paul J'arrive vers 18 h` arrive en direct d'un nœud de confiance, **Then** un SMS « J'arrive vers 18 h » part vers Paul, avec les réactions ⏳ puis ✅ sur le message.
2. **Given** un alias inconnu ou ambigu, un numéro brut ou un groupe, **When** `sms:<cible> …` arrive, **Then** aucun SMS ne part, un avertissement est journalisé et l'accusé dit pourquoi (pour un alias introuvable, au plus 3 alias proches).
3. **Given** `sms:paul` sans texte, **When** il arrive, **Then** rien ne part (texte vide).
4. **Given** un message direct sans préfixe `sms:` qui n'est pas une réponse, **When** il arrive, **Then** rien ne part et l'accusé rappelle l'usage (`répondre à un SMS transféré, ou sms:<alias> <texte>`).

---

### User Story 3 - Déclarer ses nœuds de confiance et activer les réponses (Priority: P3)

L'utilisateur déclare son nœud (`bsms mesh trust !abcd1234`), vérifie l'empreinte de sa clé publique, active les réponses et suit dans le journal chaque SMS né du mesh, accepté ou refusé.

**Why this priority**: c'est le verrou de sécurité, mais il ne sert qu'avec les deux premiers récits.

**Independent Test**: sans nœud de confiance, un message direct `sms:paul …` arrive : aucun SMS, un avertissement « nœud non autorisé ». Après `bsms mesh trust`, le même message produit un SMS. `bsms mesh status` montre les nœuds de confiance, l'état des réponses et le compteur horaire.

**Acceptance Scenarios**:

1. **Given** un nœud connu du nœud de bsms et qui a une clé publique, **When** `bsms mesh trust !abcd1234`, **Then** bsms retient son identifiant et sa clé publique et affiche le nom du nœud et l'empreinte de la clé, à comparer avec celle de l'appli.
2. **Given** un nœud inconnu, ou sans clé publique (firmware trop ancien), **When** `bsms mesh trust`, **Then** refus (code 2) avec la cause.
3. **Given** un message direct d'un nœud non déclaré, ou d'un nœud déclaré mais dont la clé a changé, ou un message de canal, **When** il arrive, **Then** aucun SMS ne part, aucun accusé n'est envoyé, et un avertissement est journalisé (pour une clé changée : « clé changée, refaire `bsms mesh trust` »).
4. **Given** les réponses désactivées, **When** un message direct d'un nœud de confiance arrive, **Then** aucun SMS ne part et l'accusé dit « réponses désactivées ».
5. **Given** le plafond horaire atteint, **When** un message arrive, **Then** il est refusé (pas mis en attente), journalisé, et l'accusé le dit.
6. **Given** `bsms mesh untrust !abcd1234`, **When** ce nœud écrit ensuite, **Then** plus aucun SMS ne part de ses messages.
7. **Given** le mode démo, **When** le générateur tourne, **Then** un nœud de confiance simulé répond à des SMS transférés et des SMS simulés partent, sans nœud ni téléphone réels.

### Edge Cases

- Message de canal (même privé, même depuis un nœud de confiance) : jamais de SMS ; ignoré sans accusé (conversation normale du canal).
- Message direct non chiffré par clé publique (ancien firmware, ou clé absente) : refusé, même si l'identifiant est celui d'un nœud de confiance.
- Texte mesh long : un message mesh fait au plus 233 octets ; le SMS part en plusieurs segments si besoin, comme un SMS normal.
- Texte qui commence par `mesh:` ou `sms:` dans une réponse : envoyé tel quel (pas de rebond).
- Messages émis par bsms (transferts, accusés) relus : jamais traités comme des réponses (pas de boucle).
- Nœud de bsms injoignable : les messages reçus par le nœud pendant la coupure peuvent être perdus ; bsms ne prétend pas le contraire.
- Téléphone injoignable : le SMS reste en file (principe VI) et l'accusé le dit. Un SMS au résultat inconnu n'est jamais relancé (principe III).
- Transfert arrêté (`mesh off`, échéance `--until`) : les réponses s'arrêtent aussi.
- Contact supprimé ou numéro changé entre le transfert et la réponse : refus, « contact introuvable » ; jamais d'envoi vers un ancien numéro.
- `direct` est un nom réservé pour les droits : un canal du nœud nommé `direct` ne peut être visé ni par `mesh:direct` ni par `mesh allow … direct`, et `bsms mesh status` le signale.
- Plusieurs nœuds de confiance (ex. nœud de poche et nœud de voiture) : chacun reçoit les transferts directs et peut répondre.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: Pendant que `bsms serve` tourne et que les réponses sont actives, bsms MUST rester connecté en permanence au nœud désigné par `mesh.node` (et à lui seul), sans programme externe, par USB série ou TCP comme la 025, pour recevoir les messages directs dès leur arrivée. Les envois de la file mesh passent alors par cette même connexion. Si la connexion tombe, bsms la rétablit (nouvel essai chaque minute, « nœud perdu » puis « nœud retrouvé » comme la 025) ; les messages arrivés pendant la coupure peuvent être perdus. Réponses inactives, ou hors de `serve` : comportement de la 025 inchangé (connexion le temps d'un échange).
- **FR-002**: Un message mesh MUST produire un SMS seulement si **toutes** ces conditions sont vraies : les réponses sont actives ; c'est un message direct au nœud de bsms ; il est chiffré par clé publique ; l'émetteur est un nœud de confiance et sa clé publique est celle retenue par bsms ; il désigne un destinataire sans ambiguïté ; le plafond horaire n'est pas atteint. Aucun message de canal ne produit de SMS.
- **FR-003**: Le destinataire MUST être désigné par l'un de ces deux moyens :
  - une **réponse** (fonction « répondre » de l'appli) à un message direct que bsms a transféré depuis un SMS : le destinataire est l'expéditeur de ce SMS ;
  - un préfixe `sms:<alias>` en tête du message, où l'alias désigne **un seul contact** du carnet, avec un numéro.
- **FR-004**: Un message mesh MUST NOT produire de SMS vers un numéro brut, un groupe, plusieurs destinataires, ou un contact sans numéro (principe III).
- **FR-005**: `bsms mesh trust <!id>` MUST retenir l'identifiant et la clé publique d'un nœud connu du nœud de bsms, et afficher son nom et l'empreinte de sa clé. `bsms mesh untrust <!id>` MUST le retirer, et `bsms mesh status` MUST lister les nœuds de confiance. Aucun nœud n'est de confiance par défaut. Un changement de clé d'un nœud de confiance MUST bloquer ses messages jusqu'à un nouveau `trust`.
- **FR-006**: Un SMS reçu qui commence par `mesh:` **sans nom de canal** (`mesh: Tu es bien arrivé ?`) MUST être transféré en message direct chiffré à chaque nœud de confiance, via la file mesh de la 025 (espacement, plafond, expiration, découpage `k/n`, `<nom> : <texte>`), si le transfert est actif, que l'expéditeur est un contact autorisé au direct et qu'il existe au moins un nœud de confiance ; sinon un avertissement dit pourquoi, comme FR-009 de la 025. Le droit au direct se gère comme un canal : `bsms mesh allow <contact|groupe> direct`. `mesh:<canal>` reste le transfert sur un canal de la 025, inchangé. Le transfert en direct fonctionne même si les réponses sont désactivées.
- **FR-007**: Le texte du SMS MUST être le texte du message, sans le préfixe `sms:<alias>`, espaces de tête et de fin retirés, sans nom ajouté. Un texte vide est refusé.
- **FR-008**: Les SMS nés du mesh MUST passer par la file SMS existante et être envoyés dès que possible (principe VI), avec l'origine « mesh » (nœud émetteur, message visé) conservée et visible.
- **FR-009**: Un même message mesh (même nœud émetteur, même identifiant de paquet) MUST produire au plus un SMS, même reçu plusieurs fois ou après un redémarrage.
- **FR-010**: bsms MUST NOT traiter comme réponse ses propres messages (transferts, accusés).
- **FR-011**: Les SMS nés du mesh MUST être plafonnés à 10 par heure glissante par défaut (réglable de 1 à 60). Au-delà, les messages sont refusés (pas mis en attente), avec un avertissement une seule fois par blocage.
- **FR-012**: Pour chaque message direct d'un nœud de confiance, bsms MUST accuser réception sur trois niveaux :
  - **radio** : l'accusé natif du message direct (le nœud de la maison l'a reçu), quel que soit le résultat ;
  - **réaction** emoji sur le message de l'utilisateur : ⏳ dès que le SMS est mis en file, ✅ quand le téléphone l'a accepté (jamais présenté comme une livraison, principe III), ❌ en cas d'échec ou de résultat inconnu ;
  - **texte** court, en réponse au message, **seulement en cas de refus ou d'échec**, avec la cause (réponses désactivées, destinataire introuvable ou ambigu et au plus 3 alias proches, texte vide, plafond atteint, échec, résultat inconnu).
  Un doublon ne produit aucun nouvel accusé. Aucun accusé (ni réaction ni texte) n'est envoyé à un nœud non de confiance, pour un message non authentifié ou pour un message de canal. Les accusés passent avant les autres messages de la file mesh et ne comptent pas dans son plafond horaire ; ils restent soumis à l'espacement minimal entre deux messages.
- **FR-013**: Les réponses MUST être désactivées par défaut, s'activer et se désactiver explicitement (syntaxe au choix du plan), et s'arrêter avec le transfert (`mesh off`, échéance). `bsms mesh status` MUST montrer leur état, les nœuds de confiance, le nombre de SMS nés du mesh sur l'heure et le plafond. `bsms mesh on` avec réponses actives MUST avertir s'il n'y a aucun nœud de confiance.
- **FR-014**: bsms MUST conserver le lien entre chaque message transféré en direct (chaque morceau `k/n`) et le SMS d'origine aussi longtemps que le journal, pour reconnaître une réponse. Une réponse à un message plus ancien est refusée.
- **FR-015**: Chaque message direct reçu, SMS mis en file, refus (cause : réponses inactives, nœud non autorisé, clé changée, non chiffré, destinataire introuvable ou ambigu, plafond, texte vide, doublon) et accusé MUST être un événement du journal de la famille `mesh_`, avec le nœud émetteur et le contact, **sans le texte** (principe II). Les refus sont au niveau avertissement.
- **FR-016**: L'API de `bsms serve` MUST exposer en lecture seule l'état des réponses, les nœuds de confiance (identifiant, nom, empreinte) et les SMS nés du mesh (sans texte). Aucune route ne modifie la confiance ni n'envoie de SMS depuis le mesh.
- **FR-017**: En démo, un nœud de confiance simulé MUST répondre à des SMS transférés et envoyer des `sms:<alias>`, qui produisent des SMS simulés ; rien n'est émis vers un nœud ou un téléphone réels.
- **FR-018**: Les tests automatiques MUST couvrir l'authentification (nœud, clé, chiffrement), la reconnaissance des réponses, la résolution des alias, les doublons et le plafond, sans nœud ni téléphone (principe IV).

### Key Entities

- **Nœud de confiance** : identifiant du nœud, nom (tel que connu à la déclaration), clé publique retenue, date de déclaration.
- **Message direct reçu** : nœud émetteur, identifiant de paquet, chiffré par clé publique ou non, message visé (pour une réponse), heure, résultat (SMS mis en file, refusé et cause).
- **Lien de transfert direct** : pour chaque message direct émis par bsms (chaque morceau `k/n`), l'identifiant de paquet, le nœud destinataire et le SMS reçu d'origine.
- **SMS né du mesh** : un SMS de la file SMS existante, avec l'origine mesh (message direct reçu).
- **Réglages** : réponses actives ou non, plafond horaire.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Sur le banc sans matériel, une réponse écrite dans l'appli à un SMS transféré en direct produit un SMS en file vers le bon contact en moins de 15 s, et la réaction ⏳ apparaît sur le message dans l'appli.
- **SC-002**: 100 % des messages qui ne viennent pas d'un nœud de confiance authentifié (canal, nœud inconnu, clé changée, message non chiffré par clé publique) ne produisent aucun SMS ni accusé.
- **SC-003**: 100 % des messages sans destinataire sûr (alias inconnu ou ambigu, numéro brut, groupe, réponse non reconnue) ne produisent aucun SMS.
- **SC-004**: Un même message reçu 2 fois ou plus produit exactement un SMS, y compris à travers un redémarrage de `bsms serve`.
- **SC-005**: Avec le plafond par défaut, pas plus de 10 SMS nés du mesh en une heure glissante.
- **SC-006**: Aucun texte de message dans les journaux, événements ou réponses API.
- **SC-007**: Aucune boucle : un SMS transféré puis une réponse produisent exactement un message direct par nœud de confiance, un SMS et ses réactions (⏳ puis ✅ ou ❌), sans aucun texte d'accusé en cas de succès.

## Assumptions

- Les nœuds de l'utilisateur et celui de bsms ont un firmware Meshtastic 2.5 ou plus (messages directs chiffrés par clé publique). Le nœud de bsms transmet à bsms, pour chaque message direct reçu, l'indication du chiffrement par clé publique et la clé de l'émetteur ; c'est à vérifier au plan sur le banc.
- L'appli Meshtastic affiche les réactions emoji (tapback) sur un message et l'accusé radio d'un message direct ; à vérifier au plan sur le banc. Une appli qui n'affiche pas les réactions montre au moins l'accusé radio et les textes de refus.
- La fonction « répondre » de l'appli Meshtastic indique l'identifiant du message visé ; une réponse faite en recopiant le texte n'est pas reconnue (utiliser `sms:<alias>`).
- L'émetteur étant authentifié comme l'utilisateur lui-même, tout contact du carnet avec un numéro peut être destinataire ; aucun droit par contact n'est exigé en plus (les droits de la 025 restent ceux du sens SMS → mesh).
- Les SMS nés du mesh partent du téléphone relié à bsms, donc du numéro de l'utilisateur. Le texte part tel quel, sans signature ajoutée.
- Le plafond de 10 SMS par heure limite les dégâts si le nœud de l'utilisateur est perdu ou volé ; `bsms mesh untrust` coupe l'accès. Il est indépendant du plafond de la file mesh (20 messages par heure).
- La clé privée du nœud de bsms et celles des canaux restent dans les nœuds ; bsms ne retient que des clés **publiques** de nœuds de confiance.
- Hors périmètre : SMS depuis un canal, code secret, écriture par l'API (#86, après 024), commandes bsms pilotées depuis le mesh, envoi groupé depuis le mesh, MMS, configuration du nœud par bsms, gestion dans `bsms console` (#85).
