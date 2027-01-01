# Feature Specification: Un numéro, un seul contact

**Feature Branch**: `026-unique-contact-number`

**Created**: 2027-01-01

**Status**: Draft

**Input**: User description: "Numéro unique dans le carnet : refuser les doublons et aider à les fusionner (#84). Il faut fixer l'issue du numéro unique avant de coder la 025 (Meshtastic)."

## Contexte

Aujourd'hui, le carnet accepte plusieurs contacts avec le même numéro (spec 003 : « Deux contacts avec le même numéro sous des alias différents : permis »). Mais l'import vCard les refuse déjà (« numéro déjà présent »). Ailleurs, ces doublons créent de l'ambiguïté :

- la réception affiche l'expéditeur « ambigu » ;
- un STOP venu d'un numéro partagé n'est appliqué à personne ;
- le transfert Meshtastic (025) refusera ces expéditeurs ;
- les webhooks (#83) hériteraient du même problème.

Dans bsms, un contact est d'abord un numéro. Un téléphone partagé se modélise en un seul contact (ex. « parents »). Cette feature fait de « un numéro, un seul contact » la règle du carnet, et aide à résorber les doublons existants sans rien perdre.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Refuser un numéro déjà pris (Priority: P1)

L'utilisateur ajoute ou modifie un contact avec un numéro déjà porté par un autre contact. bsms refuse, nomme le contact qui a ce numéro et propose quoi faire.

**Why this priority**: c'est ce qui empêche de nouveaux doublons. Sans ça, le reste ne sert qu'à éponger.

**Independent Test**: `bsms contact add maman +687000001`, puis `bsms contact add claire +687000001` : refus, code 2, message qui nomme `maman`. Le carnet ne contient qu'un contact pour ce numéro.

**Acceptance Scenarios**:

1. **Given** `maman` au +687000001, **When** `bsms contact add claire +687000001`, **Then** rien n'est ajouté, le code est 2 et le message dit « numéro déjà utilisé par maman » avec les commandes utiles (`bsms contact edit maman …`, `bsms contact rm maman`).
2. **Given** `maman` au +687000001 et `papa` au +687000002, **When** `bsms contact edit papa --number +687000001`, **Then** la modification est refusée de la même façon et `papa` garde son numéro.
3. **Given** le pays réglé à +687, **When** on ajoute `claire 000001` (numéro local équivalent à +687000001), **Then** le refus s'applique aussi : la comparaison se fait sur le numéro normalisé.
4. **Given** `maman` au +687000001, **When** `bsms contact edit maman --number +687000001` (même numéro) ou une modification d'un autre champ, **Then** c'est accepté.
5. **Given** la console (`bsms console`, fiche de contact), **When** on saisit un numéro déjà pris, **Then** le formulaire affiche le même refus et ne ferme pas.
6. **Given** `--json`, **When** le refus se produit, **Then** la sortie JSON porte l'erreur, le code 2 et l'alias du contact qui a le numéro.

---

### User Story 2 - Trouver les doublons existants (Priority: P1)

Une base créée avant cette version peut déjà contenir des doublons. L'utilisateur les liste d'une commande et les repère dans la liste des contacts.

**Why this priority**: la règle ne supprime rien. Il faut donc pouvoir trouver les doublons pour les corriger, notamment avant le transfert Meshtastic.

**Independent Test**: base avec `papa` et `mamie` au même numéro : `bsms contact duplicates` les montre ensemble avec leur numéro, code 0 ; sur un carnet sain : « aucun doublon ».

**Acceptance Scenarios**:

1. **Given** deux contacts ou plus partageant un numéro, **When** `bsms contact duplicates`, **Then** chaque numéro partagé est listé avec ses contacts (alias, nom, groupes, refus de SMS) et la commande de fusion suggérée.
2. **Given** un carnet sans doublon, **When** `bsms contact duplicates`, **Then** le message dit qu'il n'y en a aucun, code 0.
3. **Given** des doublons, **When** `bsms contact list`, **Then** les contacts concernés sont marqués comme doublons, avec un rappel de `bsms contact duplicates`.
4. **Given** `--json` ou `--mask`, **When** on liste les doublons, **Then** la sortie suit les règles habituelles (JSON complet, numéros masqués à l'écran).

---

### User Story 3 - Fusionner deux contacts (Priority: P2)

L'utilisateur fusionne un doublon dans le contact qu'il garde : groupes, champs et refus de SMS sont repris, puis le doublon disparaît.

**Why this priority**: sans fusion, corriger un doublon demande plusieurs commandes et fait perdre des informations (groupes, e-mail…).

**Independent Test**: `papa` (groupe `famille`, e-mail) et `mamie` (groupe `voisins`) au même numéro : `bsms contact merge papa mamie` → `papa` est dans `famille` et `voisins`, garde son e-mail, et `mamie` n'existe plus.

**Acceptance Scenarios**:

1. **Given** `papa` et `mamie` au même numéro, **When** `bsms contact merge papa mamie`, **Then** `papa` rejoint tous les groupes de `mamie`, reprend les champs que `papa` n'avait pas, et `mamie` est supprimé, le tout d'un seul bloc.
2. **Given** un champ rempli des deux côtés avec des valeurs différentes, **When** on fusionne, **Then** la valeur du contact gardé reste, et la sortie liste les valeurs abandonnées pour que rien ne se perde sans le savoir.
3. **Given** l'un des deux contacts a refusé les SMS (STOP), **When** on fusionne, **Then** le contact gardé refuse les SMS, avec la date du refus la plus ancienne.
4. **Given** deux contacts de numéros différents, **When** `bsms contact merge a b`, **Then** rien n'est fait, code 2, le message dit que la fusion ne vaut que pour un même numéro.
5. **Given** un terminal, **When** on fusionne, **Then** un résumé est affiché et une confirmation demandée ; `--yes` l'évite. Hors terminal sans `--yes`, c'est refusé (code 2).
6. **Given** des SMS déjà envoyés ou reçus, **When** on fusionne, **Then** l'historique reste intact. Les SMS en file vers ce numéro partent comme prévu.

### Edge Cases

- Numéro local sans indicatif réglé (pays absent) : comparé tel qu'il est enregistré. Le même numéro écrit une fois en local et une fois en international n'est reconnu comme doublon qu'une fois le pays réglé. `bsms contact duplicates` le signale alors.
- Import vCard : comportement inchangé (fiche ignorée, « numéro déjà présent »). `--replace` ne remplace que le contact du même alias, jamais un autre contact qui a le numéro.
- Plus de deux contacts sur un numéro : fusion deux à deux, répétée.
- Fusionner un contact avec lui-même : refusé (code 2).
- Identifiant client (unique) présent sur les deux contacts : celui du gardé reste, l'autre est listé comme abandonné. Présent seulement sur le doublon : repris.
- Base de démo : aucun doublon dans les données fournies.
- Journal : les changements du carnet ne sont pas journalisés aujourd'hui ; la fusion non plus.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: L'ajout d'un contact MUST être refusé (code 2) si son numéro normalisé est déjà celui d'un autre contact. Le message nomme ce contact et propose les commandes utiles.
- **FR-002**: La modification du numéro d'un contact MUST être refusée (code 2) si le nouveau numéro normalisé est déjà celui d'un autre contact. Une modification qui ne change pas le numéro reste possible, même pour un doublon ancien.
- **FR-003**: Les mêmes refus MUST s'appliquer partout où un contact est créé ou modifié : ligne de commande, console, import vCard (déjà le cas).
- **FR-004**: Les doublons existants MUST être conservés tels quels à la mise à jour : aucune suppression ni modification automatique.
- **FR-005**: `bsms contact duplicates` MUST lister les numéros portés par plusieurs contacts, avec ces contacts et la fusion suggérée. Sans doublon, il le dit. Code 0 dans les deux cas. `--json` et le masquage suivent les règles habituelles.
- **FR-006**: `bsms contact list` MUST marquer les contacts en doublon.
- **FR-007**: `bsms contact merge <gardé> <doublon>` MUST, d'un seul bloc :
  - ajouter le gardé à tous les groupes du doublon ;
  - compléter les champs vides du gardé avec ceux du doublon ;
  - garder le refus de SMS s'il existe d'un côté ou de l'autre (date la plus ancienne) ;
  - supprimer le doublon ;
  - afficher les valeurs abandonnées.

  La fusion est refusée (code 2) si les numéros diffèrent ou si les deux alias sont identiques.
- **FR-008**: `bsms contact merge` MUST demander confirmation au terminal, accepter `--yes`, et refuser hors terminal sans `--yes` (code 2).
- **FR-009**: Une fusion MUST être atomique : en cas d'erreur, aucun des deux contacts n'est modifié.
- **FR-010**: L'historique des SMS envoyés et reçus et la file MUST rester inchangés par une fusion.
- **FR-011**: L'aide, le README et les notes de version MUST annoncer le changement de règle (la spec 003 permettait les doublons) et la façon de résorber les doublons.

### Key Entities

- **Contact** : alias unique, numéro désormais unique (pour les nouveaux ajouts et changements de numéro), champs facultatifs, groupes, refus de SMS.
- **Doublon** : un numéro porté par plusieurs contacts dans une base existante.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Après la mise à jour, aucun nouveau doublon ne peut être créé, quelle que soit l'interface (ligne de commande, console, import).
- **SC-002**: Une base avec des doublons se met à jour sans perte : le nombre de contacts est identique avant et après.
- **SC-003**: Un doublon se résorbe en une commande, sans perdre de groupe ni de refus de SMS.
- **SC-004**: `bsms contact duplicates` retrouve 100 % des doublons d'un jeu de test, y compris ceux révélés par le réglage du pays.

## Assumptions

- La règle vaut pour le numéro normalisé : format international quand le pays est réglé, sinon tel quel.
- Aucune contrainte d'unicité stricte en base tant que des doublons anciens peuvent exister. La règle est appliquée par bsms à chaque ajout et modification.
- Un téléphone partagé se représente par un seul contact au nom commun. Les groupes restent le moyen de regrouper des personnes.
- Le transfert Meshtastic (025) garde son refus des expéditeurs ambigus pour les bases qui n'ont pas encore fusionné leurs doublons.
- Hors périmètre : détection de numéros proches mais différents (fautes de frappe), fusion automatique, fusion de groupes.
