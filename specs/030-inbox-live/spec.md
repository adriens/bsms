# Feature Specification: SMS reçus en direct (`inbox list --follow` et fichier `inbox.file`)

**Feature Branch**: `030-inbox-live`

**Created**: 2027-01-03

**Status**: Draft

**Input**: User description: « 154+155 » : suivre en direct les SMS reçus avec l'expéditeur et le texte (#154), et les écrire dans un fichier JSON Lines que l'on suit avec `tail -F | jq` (#155).

## Contexte

- Sans `bsms serve`, `bsms inbox fetch --watch` relève le téléphone et affiche les SMS reçus.
- Avec `bsms serve`, `inbox fetch` est refusé : `serve` relève seul toutes les `inbox.interval`.
  `bsms events --follow --name sms_received` signale une réception, mais sans numéro ni texte
  (le journal ne contient pas de données personnelles). Il faut ensuite lancer
  `bsms inbox show <id>`.
- `bsms inbox list` affiche les SMS reçus enregistrés en base, avec des filtres (`--from`,
  `--unread`, `--stop`, `--since`, `--until`), `--json` et `--mask`.
- Les réglages `inbox.*` se gèrent avec `bsms config set`.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Suivre les SMS reçus en direct dans le terminal (Priority: P1)

Pendant que `bsms serve` tourne, l'utilisateur lance `bsms inbox list --follow`. Il voit
d'abord les derniers SMS reçus, puis chaque nouveau SMS dès qu'il est enregistré en base, avec
l'expéditeur et le texte, jusqu'à Ctrl-C. La commande marche aussi avec un
`bsms inbox fetch --watch` lancé dans un autre terminal.

**Why this priority**: c'est le besoin principal. Aujourd'hui, avec `serve`, il n'existe aucun
moyen de voir le texte d'un SMS reçu sans lancer une seconde commande.

**Independent Test**: lancer `inbox list --follow`, ajouter un SMS reçu en base depuis un autre
processus, puis vérifier qu'il s'affiche en moins de 2 secondes, une seule fois.

**Acceptance Scenarios**:

1. **Given** une base avec 3 SMS reçus, **When** l'utilisateur lance `bsms inbox list --follow`,
   **Then** les 3 SMS s'affichent, puis la commande attend sans rendre la main.
2. **Given** `inbox list --follow` en cours, **When** un autre processus enregistre un SMS reçu,
   **Then** il s'affiche en moins de 2 secondes, avec l'expéditeur et le texte.
3. **Given** `--follow --from famille`, **When** un SMS arrive d'un numéro hors du groupe,
   **Then** rien ne s'affiche ; un SMS d'un membre du groupe s'affiche.
4. **Given** `--follow --json`, **When** des SMS arrivent, **Then** chacun s'affiche sur une
   ligne JSON, identique à un objet de `inbox list --json`.
5. **Given** `--follow --mask`, **When** un SMS arrive, **Then** le numéro et le nom de famille
   sont masqués, comme dans `inbox list --mask`.
6. **Given** `--follow`, **When** des SMS s'affichent, **Then** ils ne sont pas marqués lus.
7. **Given** `--follow --until 2027-01-01`, **Then** la commande est refusée (code 2) avec un
   message qui explique l'incompatibilité.
8. **Given** ni `serve` ni `inbox fetch --watch` ne tournent, **When** l'utilisateur lance
   `--follow`, **Then** un avertissement sur stderr indique qu'aucune relève n'est active et
   comment en lancer une ; la commande suit quand même la base.

---

### User Story 2 - Un fichier des SMS reçus, à suivre avec `tail -F | jq` (Priority: P2)

L'utilisateur active `bsms config set inbox.file ~/.local/share/bsms/inbox.jsonl`. À chaque
SMS **nouveau** enregistré par une relève (`serve`, `inbox fetch` ou `inbox fetch --watch`),
bsms ajoute une ligne JSON à la fin de ce fichier. L'utilisateur le suit et le filtre avec les
outils Unix habituels :
`tail -F ~/.local/share/bsms/inbox.jsonl | jq -r 'select(.text | test("code"; "i")) | .text'`.

**Why this priority**: il s'intègre à n'importe quel script ou outil sans rien lancer de plus
que `serve`. Il est optionnel et désactivé par défaut.

**Independent Test**: activer le réglage, faire une relève qui trouve 2 SMS nouveaux et 1 déjà
connu, puis vérifier que le fichier contient exactement 2 lignes JSON valides, en 0600.

**Acceptance Scenarios**:

1. **Given** `inbox.file` non réglé (défaut), **When** des SMS arrivent, **Then** aucun fichier
   n'est créé.
2. **Given** `inbox.file` réglé sur `~/x/inbox.jsonl` alors que `~/x` n'existe pas, **When** un
   SMS nouveau arrive, **Then** le dossier est créé (0700), le fichier aussi (0600), et il
   contient une ligne.
3. **Given** un SMS déjà en base, relevé une seconde fois, **Then** aucune ligne n'est ajoutée.
4. **Given** une ligne du fichier, **Then** elle a exactement les champs d'un objet de
   `inbox list --json` pour ce SMS, se termine par un saut de ligne et n'est jamais coupée.
5. **Given** `bsms config set inbox.file relatif.jsonl`, **Then** le réglage est refusé (code 2).
6. **Given** `bsms config set inbox.file ""`, **Then** l'écriture du fichier s'arrête ; le
   fichier existant est conservé.
7. **Given** un fichier non inscriptible (droits, disque plein), **When** un SMS nouveau arrive,
   **Then** le SMS est bien enregistré en base, un avertissement s'affiche sur stderr, un
   événement `inbox_file_failed` (sans numéro ni texte) est inscrit au journal, et la relève
   continue.
8. **Given** `BSMS_MASK` actif, **Then** le fichier contient quand même les données complètes.
9. **Given** `inbox purge` ou `inbox.retention`, **Then** le fichier n'est pas modifié.
10. **Given** le fichier vidé ou recréé par logrotate, **When** un SMS nouveau arrive,
    **Then** la ligne est ajoutée au nouveau fichier.

### Edge Cases

- Plusieurs SMS enregistrés d'un coup : `--follow` les affiche tous, dans l'ordre de réception,
  chacun une seule fois.
- Base pas encore créée ou vide : `--follow` attend sans erreur.
- `--follow --limit N` : `N` limite seulement l'affichage initial.
- `--follow --since 2h` : l'affichage initial commence à cette date, puis le suivi continue.
- `--follow --unread` : un SMS lu par un autre processus après son affichage n'est pas retiré.
- `--follow` en mode démo : suit la base de démonstration.
- Le fichier `inbox.file` est dans le même dossier qu'un autre processus bsms qui écrit aussi :
  chaque ligne est écrite d'un bloc, les lignes ne se mélangent pas.
- `bsms about` et `config list` affichent le réglage `inbox.file`.

## Requirements *(mandatory)*

### Functional Requirements

**Suivi en direct (`inbox list --follow`)**

- **FR-001**: `bsms inbox list --follow` MUST afficher d'abord les SMS que `inbox list`
  afficherait avec les mêmes options, puis chaque SMS reçu enregistré ensuite, jusqu'à
  interruption (Ctrl-C, code 0).
- **FR-002**: un nouveau SMS MUST s'afficher au plus 2 secondes après son enregistrement en
  base, par n'importe quel processus.
- **FR-003**: `--follow` MUST respecter `--from`, `--unread`, `--stop`, `--since`, `--limit`
  (affichage initial seulement), `--json` (une ligne par SMS) et `--mask`.
- **FR-004**: `--follow` MUST NOT marquer les SMS lus ni relever le téléphone lui-même.
- **FR-005**: `--follow` avec `--until` MUST être refusé (code 2).
- **FR-006**: quand aucune relève n'est active (ni `serve` ni `inbox fetch --watch`), `--follow`
  MUST l'indiquer une fois sur stderr, sans s'arrêter.
- **FR-007**: chaque SMS MUST s'afficher une seule fois, dans l'ordre d'enregistrement.

**Fichier des SMS reçus (`inbox.file`)**

- **FR-008**: un réglage `inbox.file` MUST activer le fichier et choisir son emplacement ; vide
  (défaut) = désactivé. `~` est développé ; un chemin relatif est refusé (code 2).
- **FR-009**: chaque relève (`serve`, `inbox fetch`, `inbox fetch --watch`) MUST ajouter une
  ligne au fichier pour chaque SMS **nouveau** enregistré en base, jamais pour un doublon.
- **FR-010**: la ligne MUST être l'objet JSON de `inbox list --json` pour ce SMS, écrite en un
  seul bloc terminé par un saut de ligne, toujours en fin de fichier.
- **FR-011**: le dossier parent MUST être créé en 0700 s'il manque ; le fichier MUST être créé
  en 0600.
- **FR-012**: le masquage (`--mask`, `BSMS_MASK`) MUST NOT s'appliquer au fichier.
- **FR-013**: un échec d'écriture MUST donner un avertissement sur stderr et un événement
  `inbox_file_failed` sans contenu personnel ; il MUST NOT empêcher l'enregistrement en base ni
  arrêter la relève.
- **FR-014**: bsms MUST NOT réécrire, tronquer ou purger le fichier ; un fichier vidé ou recréé
  par un outil externe MUST être repris tel quel.
- **FR-015**: `bsms about`, `config list`, l'aide de `config` et la complétion MUST présenter
  `inbox.file`.

**Documentation**

- **FR-016**: le README (section réception des SMS) MUST décrire `--follow`, le fichier, des
  exemples `tail -F | jq` (dont `jq --unbuffered` dans une chaîne), la confidentialité (0600,
  pas de masquage) et la rotation (logrotate `copytruncate`). La skill MUST mentionner les deux.

### Key Entities

- **SMS reçu** : l'objet déjà publié par `inbox list --json` (identifiant, expéditeur, nom du
  contact, texte, date, lu, demande de désinscription…). Aucun nouveau champ.
- **Réglage `inbox.file`** : chemin absolu du fichier JSON Lines, ou vide.
- **Événement `inbox_file_failed`** : échec d'écriture du fichier, avec la cause technique,
  sans numéro ni texte.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: avec `serve` en marche, l'utilisateur voit l'expéditeur et le texte d'un SMS reçu
  avec une seule commande, sans aucune autre action.
- **SC-002**: un SMS enregistré s'affiche dans `--follow` en moins de 2 secondes, dans 100 % des
  essais.
- **SC-003**: après N relèves, le fichier contient exactement une ligne par SMS nouveau, et
  chaque ligne est du JSON valide (0 doublon, 0 ligne coupée).
- **SC-004**: un échec d'écriture du fichier ne fait perdre aucun SMS en base.
- **SC-005**: avec le réglage par défaut, aucune donnée personnelle n'est écrite hors de la
  base.

## Assumptions

- Le délai de réception dépend de `inbox.interval` (relève périodique) ; la notification poussée
  par le téléphone (MAP MNS) est hors périmètre.
- `--follow` se réveille par le même mécanisme que `events --follow`.
- Détecter une relève active s'appuie sur ce que bsms sait déjà (un `serve` ou un `--watch` en
  cours) ; un faux négatif ne donne qu'un avertissement.
- La rotation du fichier est laissée à logrotate ou équivalent.
- Hors périmètre : Maildir, `bsms mount` (FUSE), nouvelle commande dédiée.
