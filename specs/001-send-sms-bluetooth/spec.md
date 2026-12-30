# Feature Specification: Envoi de SMS depuis Linux via un téléphone appairé en Bluetooth

**Feature Branch**: `001-send-sms-bluetooth`

**Created**: 2026-12-31

**Status**: Draft (rétro-spécification du code existant)

**Input**: User description: "bsms, une CLI pour envoyer des SMS depuis Linux via Bluetooth MAP, en utilisant la SIM d'un téléphone Android appairé (sans câble, Wi-Fi ni cloud)"

## Clarifications

### Session 2026-12-31

- Q: Que doit faire `bsms send` quand le texte dépasse la taille d'un seul SMS ? → A: Envoyer quand même, avec un avertissement sur stderr indiquant le nombre estimé de SMS.
- Q: Faut-il une sortie lisible par machine pour les scripts ? → A: Oui, option `--json` sur toutes les commandes.
- Q: Faut-il exiger le format international pour le numéro ? → A: Non, numéros locaux et internationaux acceptés ; le téléphone interprète les numéros locaux.
- Q: Faut-il une option de diagnostic ? → A: Oui, `--verbose` affiche les étapes et la trace D-Bus complète sur stderr.
- Q: Les options doivent-elles être acceptées après le numéro et le texte ? → A: Oui, n'importe où ; `--` marque la fin des options.
- Q: Quelle bibliothèque pour l'interface en ligne de commande ? → A: Cobra (commandes et options) avec Fang (aide et erreurs stylées, `--version`, complétion, page de manuel).
- Q: Avec quel outil construire le projet ? → A: go-task (`Taskfile.yml`) pour compiler, tester et installer.
- Q: Comment colorer la sortie dans le terminal ? → A: Avec les bibliothèques Charmbracelet (Lip Gloss), cohérentes avec le thème Fang.
- Q: Comment envoyer la sortie d'une commande par SMS ? → A: Par un pipe : `cmd | bsms send <numéro>` (texte omis) ou `cmd | bsms send <numéro> -` lit le texte sur l'entrée standard.
- Q: Comment publier les versions sur GitHub ? → A: Avec GoReleaser, en releases GitHub immuables (non modifiables une fois publiées).
- Q: Quelle taille maximale pour un texte (notamment pipé) ? → A: Refus au-delà de 3 SMS (code 2), sans dérogation ; avertissement pour 2 ou 3 SMS.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Envoyer un SMS (Priority: P1)

Un utilisateur Linux envoie un SMS à un numéro depuis son terminal ; le message part avec la SIM de son téléphone appairé.

**Why this priority**: C'est la raison d'être de l'outil.

**Independent Test**: `bsms send +687XXXXXX "hello"` avec un téléphone appairé et autorisé ; le SMS apparaît dans les messages envoyés du téléphone.

**Acceptance Scenarios**:

1. **Given** un unique téléphone compatible appairé et autorisé, **When** l'utilisateur lance `bsms send <numéro> <texte>`, **Then** le téléphone accepte le message, la commande affiche « accepté par le téléphone » et sort avec le code 0.
2. **Given** la sortie d'une commande pipée (`uptime | bsms send <numéro>`), **When** le texte est omis ou vaut `-`, **Then** tout le contenu lu sur l'entrée standard est envoyé comme texte du SMS.
3. **Given** l'option `--dry-run`, **When** l'utilisateur lance `send`, **Then** le message formaté est affiché et rien n'est envoyé (aucun téléphone requis).
4. **Given** l'option `--json`, **When** l'envoi est accepté, **Then** stdout contient un unique objet JSON décrivant le résultat, et le code de sortie est 0.
5. **Given** un délai dépassé ou une interruption pendant le transfert, **When** le résultat n'est pas connu, **Then** la commande sort avec le code 3 et invite à vérifier sur le téléphone avant de relancer.

---

### User Story 2 - Vérifier l'accès (Priority: P2)

L'utilisateur vérifie que le PC peut accéder aux messages du téléphone, sans rien envoyer.

**Why this priority**: Permet de diagnostiquer l'appairage et l'autorisation avant un envoi réel.

**Independent Test**: `bsms check` affiche les dossiers de messages du téléphone.

**Acceptance Scenarios**:

1. **Given** un téléphone autorisé, **When** `bsms check`, **Then** la commande affiche « accès aux messages OK » avec la liste des dossiers, code 0.
2. **Given** un téléphone hors de portée ou non autorisé, **When** `bsms check`, **Then** un message d'erreur explicite est affiché, code 1.

---

### User Story 3 - Lister les téléphones compatibles (Priority: P3)

L'utilisateur liste les téléphones appairés capables d'accès aux messages, pour choisir lequel utiliser.

**Why this priority**: Utile seulement quand plusieurs téléphones sont appairés.

**Independent Test**: `bsms devices` affiche adresse, nom et état de connexion.

**Acceptance Scenarios**:

1. **Given** des téléphones appairés compatibles, **When** `bsms devices`, **Then** chacun est listé (adresse, nom, connecté/déconnecté), triés par adresse.
2. **Given** aucun téléphone compatible, **When** `bsms devices`, **Then** erreur « aucun téléphone appairé compatible », code 1.

---

### Edge Cases

- Texte omis alors que l'entrée standard est un terminal (rien n'est pipé) : erreur d'usage (code 2), sans attente de saisie.
- Entrée pipée vide ou ne contenant que des espaces (commande sans sortie) : « texte vide », code 2, rien n'est envoyé.
- Plusieurs téléphones compatibles sans `--device` ni `BSMS_DEVICE` : erreur demandant de préciser `--device`.
- Numéro avec séparateurs (espaces, points, tirets, parenthèses) : séparateurs retirés ; numéro final invalide (hors `+?` suivi de 3 à 15 chiffres) : refus.
- Texte vide, non UTF-8 ou contenant `END:MSG` : refus avant tout envoi.
- Texte de 2 ou 3 SMS (au-delà de 160 caractères GSM 7 bits, ou 70 si le texte exige l'UCS-2) : envoyé tel quel, avec un avertissement sur stderr indiquant le nombre estimé de SMS (le découpage est fait par le téléphone).
- Texte de plus de 3 SMS (ex. sortie volumineuse d'une commande pipée) : refusé avant toute connexion, code 2, rien n'est envoyé.
- Le téléphone refuse le transfert : échec, code 1.
- Options placées après le numéro ou le texte : reconnues ; un texte commençant par `-` s'envoie après `--` (ex. `bsms send -- +687… -texte`).

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: Le système MUST proposer les commandes `devices`, `check`, `send` et `help`, ainsi que `--version`, `completion` (scripts de complétion shell) et une page de manuel générée.
- **FR-002**: Le système MUST n'envoyer des SMS que via le téléphone appairé (profil Bluetooth MAP), sans service réseau tiers.
- **FR-003**: Le système MUST choisir le téléphone via `--device`, sinon `BSMS_DEVICE`, sinon l'unique téléphone compatible.
- **FR-004**: Le système MUST normaliser et valider le numéro et le texte avant toute connexion au téléphone ; les numéros locaux (sans `+`) et internationaux sont acceptés tels quels, sans ajout d'indicatif.
- **FR-005**: Le système MUST lire le texte sur l'entrée standard jusqu'à sa fin lorsque le texte vaut `-`, ou lorsqu'il est omis et que l'entrée standard n'est pas un terminal (pipe ou redirection) ; texte omis avec une entrée standard terminal → erreur d'usage.
- **FR-006**: Le système MUST borner chaque commande par un délai (`--timeout`, 30 s par défaut).
- **FR-007**: Le système MUST distinguer les codes de sortie : 0 accepté par le téléphone, 1 échec, 2 erreur d'usage (commande, option ou nombre d'arguments invalide ; numéro ou texte invalide, vide ou de plus de 3 SMS ; texte omis sans pipe), 3 résultat inconnu ; l'habillage graphique des erreurs ne doit pas altérer ces codes ni la sortie `--json`.
- **FR-008**: Le système MUST signaler que « accepté » ne garantit pas la livraison.
- **FR-009**: Le système MUST envoyer un seul destinataire par invocation.
- **FR-010**: Le système MUST estimer le nombre de SMS (segments de 153 caractères GSM ou 67 UCS-2 au-delà d'un SMS) : pour 2 ou 3 SMS, avertir sur stderr sans bloquer l'envoi ni changer le code de sortie ; au-delà de 3 SMS, refuser avant toute connexion (erreur d'usage, code 2).
- **FR-011**: Le système MUST proposer une option `--json` sur `devices`, `check` et `send` : un unique objet JSON sur stdout (liste des téléphones ; dossiers et appareil ; résultat d'envoi `accepted` avec numéro et nombre de segments ; message bMessage pour `--dry-run`), les erreurs étant aussi émises en JSON (`error`, `code`, et pour un envoi `refused`/`unknown` : `result`, `device`, `number`, `encoding`, `segments`) avec des codes de sortie inchangés.
- **FR-012**: Le système MUST proposer une option `--verbose` sur `devices`, `check` et `send` qui écrit sur stderr les étapes (téléphone choisi, ouverture de session, transfert, statut) et la trace complète des appels et signaux D-Bus, sans modifier stdout (y compris la sortie `--json`) ni les codes de sortie.
- **FR-013**: Le système MUST accepter les options à n'importe quelle position parmi les arguments ; tout argument après `--` est positionnel.
- **FR-014**: Le système MUST colorer la sortie humaine dans le terminal (succès, avertissements, erreurs, état connecté/déconnecté de `devices`) et MUST la laisser sans couleur ni séquence d'échappement quand la sortie n'est pas un terminal, quand `NO_COLOR` est défini, et toujours pour `--json`, `--verbose` (trace) et `--dry-run` (bMessage brut).

### Key Entities

- **Téléphone compatible**: appareil Bluetooth appairé annonçant l'accès aux messages ; adresse, nom, état de connexion.
- **Message**: numéro destinataire normalisé + texte UTF-8 normalisé, encapsulé au format bMessage.
- **Résultat d'envoi**: accepté / refusé / inconnu.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Un SMS valide est accepté par le téléphone en moins de 30 s dans les conditions normales (téléphone à portée et autorisé).
- **SC-002**: 100 % des entrées invalides (numéro, texte) sont refusées avant toute connexion Bluetooth.
- **SC-003**: Aucun résultat ambigu n'est rapporté comme succès : tout délai dépassé pendant le transfert donne le code 3.
- **SC-004**: Chaque tag `vX.Y.Z` poussé produit une release GitHub publiée, complète (binaires, archives, sommes de contrôle) et marquée immuable, sans intervention manuelle.
- **SC-005**: Toute tentative de republier une version existante échoue sans altérer la release d'origine.

## Assumptions

- Linux avec BlueZ et `bluez-obexd` ; téléphone déjà appairé avec l'accès aux messages autorisé.
- Usage personnel, mono-utilisateur, en ligne de commande.
- Interface et messages en français.
- Contrainte technique : CLI en Go, construite avec Cobra et exécutée via Fang (`charm.land/fang/v2`) ; les erreurs passent par un gestionnaire d'erreurs Fang personnalisé pour respecter `--json` et les codes de sortie.
- Contrainte technique : build orchestré par go-task via un `Taskfile.yml` à la racine, avec au minimum les tâches `build`, `test`, `lint` (`go vet`) et `install` ; le README documente ces commandes à la place des appels `go` directs.
- Contrainte technique : publication des versions sur GitHub par GoReleaser (v2), déclenchée par un tag `vX.Y.Z` dans GitHub Actions ; binaires Linux statiques (amd64, arm64, armv7), archives et sommes de contrôle.
- Contrainte de publication : releases GitHub immuables (réglage « immutable releases » activé sur le dépôt) — une release publiée et son tag ne peuvent plus être modifiés ni supprimés ; toute correction passe par une nouvelle version.
- Contrainte technique : couleurs et styles du terminal via Charmbracelet Lip Gloss (`charm.land/lipgloss/v2`, déjà utilisé par Fang), avec une palette alignée sur le thème Fang.
