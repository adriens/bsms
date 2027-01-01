# Feature Specification: Un numéro, un seul contact (alias, numéro et e-mail uniques)

**Feature Branch**: `026-unique-contact-number`

**Created**: 2027-01-01

**Status**: Draft

**Input**: User description: "Numéro unique dans le carnet : refuser les doublons et aider à les fusionner (#84). Il faut fixer l'issue du numéro unique avant de coder la 025 (Meshtastic)."

## Clarifications

### Session 2027-01-01

- Q: Où appliquer la règle « un numéro, un seul contact » ? → A: Dans le schéma de la base (contrainte d'unicité sur le numéro), pas seulement dans le code. À la mise à jour, les doublons existants sont fusionnés automatiquement, puis la contrainte est posée.
- Q: Quels champs sont uniques ? → A: Alias (déjà le cas), numéro et e-mail. L'e-mail est facultatif : seuls les e-mails renseignés sont concernés, sans tenir compte de la casse.
- Q: Deux contacts de numéros différents ont le même e-mail : que fait la mise à jour ? → A: Le plus ancien garde l'e-mail ; il est retiré des autres et listé dans les valeurs abandonnées du compte rendu.

## Contexte

Aujourd'hui, le carnet accepte plusieurs contacts avec le même numéro (spec 003 : « Deux contacts avec le même numéro sous des alias différents : permis »). Mais l'import vCard les refuse déjà (« numéro déjà présent »). Ailleurs, ces doublons créent de l'ambiguïté :

- la réception affiche l'expéditeur « ambigu » ;
- un STOP venu d'un numéro partagé n'est appliqué à personne ;
- le transfert Meshtastic (025) devrait refuser ces expéditeurs ;
- les webhooks (#83) hériteraient du même problème.

Dans bsms, un contact est d'abord un numéro. Un téléphone partagé se modélise en un seul contact (ex. « parents »). Cette feature fait de « un numéro, un seul contact » une règle de la base elle-même : aucun chemin d'écriture ne peut la contourner. Les doublons existants sont fusionnés une fois pour toutes à la mise à jour, sans rien perdre, et la notion d'expéditeur ambigu disparaît.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Refuser un numéro déjà pris (Priority: P1)

L'utilisateur ajoute ou modifie un contact avec un numéro déjà porté par un autre contact. bsms refuse, nomme le contact qui a ce numéro et propose quoi faire.

**Why this priority**: c'est la règle elle-même. Sans elle, les doublons reviennent.

**Independent Test**: `bsms contact add maman +687000001`, puis `bsms contact add claire +687000001` : refus, code 2, message qui nomme `maman`. Le carnet ne contient qu'un contact pour ce numéro.

**Acceptance Scenarios**:

1. **Given** `maman` au +687000001, **When** `bsms contact add claire +687000001`, **Then** rien n'est ajouté, le code est 2 et le message dit « numéro déjà utilisé par maman » avec les commandes utiles (`bsms contact edit maman …`, `bsms contact rm maman`).
2. **Given** `maman` au +687000001 et `papa` au +687000002, **When** `bsms contact edit papa --number +687000001`, **Then** la modification est refusée de la même façon et `papa` garde son numéro.
3. **Given** le pays réglé à +687, **When** on ajoute `claire 000001` (numéro local équivalent à +687000001), **Then** le refus s'applique aussi : la comparaison se fait sur le numéro normalisé.
4. **Given** `maman` au +687000001, **When** `bsms contact edit maman --number +687000001` (même numéro) ou une modification d'un autre champ, **Then** c'est accepté.
5. **Given** la console (`bsms console`, fiche de contact), **When** on saisit un numéro déjà pris, **Then** le formulaire affiche le même refus et ne ferme pas.
6. **Given** `--json`, **When** le refus se produit, **Then** la sortie JSON porte l'erreur, le code 2 et l'alias du contact qui a le numéro.
7. **Given** `maman` avec l'e-mail `maman@exemple.nc`, **When** on donne `Maman@Exemple.nc` à un autre contact (ajout, modification ou import vCard), **Then** c'est refusé de la même façon (code 2, message qui nomme `maman`) ; à l'import, la fiche est ignorée avec « e-mail déjà présent ».
8. **Given** une écriture qui passerait à côté de ces contrôles (deux ajouts simultanés, futur chemin d'écriture), **When** elle créerait un doublon, **Then** la base la refuse quand même et bsms affiche le même message, sans jamais afficher d'erreur technique brute.

---

### User Story 2 - Fusion automatique des doublons à la mise à jour (Priority: P1)

Une base créée avant cette version peut contenir des doublons. À la première ouverture par la nouvelle version, bsms les fusionne, garde une copie de la base d'avant et dit ce qu'il a fait.

**Why this priority**: sans elle, la contrainte ne peut pas être posée sur une base qui contient des doublons, et bsms ne pourrait plus l'ouvrir.

**Independent Test**: base d'une version précédente avec `papa` (créé en premier, groupe `famille`, e-mail) et `mamie` (groupe `voisins`, note) au même numéro. Une commande quelconque de la nouvelle version : `papa` est dans `famille` et `voisins`, garde son e-mail, reprend la note de `mamie` ; `mamie` n'existe plus ; le message de mise à jour nomme les deux ; une copie de la base d'avant existe à côté.

**Acceptance Scenarios**:

1. **Given** plusieurs contacts au même numéro, **When** la base est mise à jour, **Then** le contact le plus ancien est gardé : il rejoint tous les groupes des autres, reprend les champs qu'il n'avait pas, et les autres sont supprimés.
2. **Given** un champ rempli des deux côtés avec des valeurs différentes, **When** on fusionne, **Then** la valeur du contact gardé reste, et le message liste les valeurs abandonnées pour que rien ne se perde sans le savoir.
3. **Given** l'un des contacts a refusé les SMS (STOP), **When** on fusionne, **Then** le contact gardé refuse les SMS, avec la date du refus la plus ancienne.
4. **Given** des doublons, **When** la mise à jour les fusionne, **Then** une copie de la base d'avant est conservée à côté d'elle, et le message en donne le chemin.
5. **Given** une base sans doublon, **When** elle est mise à jour, **Then** aucune copie n'est faite, aucun message n'est affiché et aucun contact ne change.
6. **Given** des SMS déjà envoyés ou reçus, ou en file, **When** on fusionne, **Then** l'historique et la file restent intacts.
7. **Given** deux contacts de numéros différents avec le même e-mail (casse comprise), **When** la base est mise à jour, **Then** le plus ancien garde l'e-mail, il est retiré des autres, et le compte rendu le liste comme valeur abandonnée. Les deux contacts restent.
8. **Given** une erreur pendant la mise à jour, **When** elle se produit, **Then** la base reste dans son état d'avant (rien de fusionné, pas de contrainte) et bsms le dit.

---

### User Story 3 - Plus d'expéditeur ambigu (Priority: P2)

Comme un numéro ne désigne plus qu'un contact, un SMS reçu a toujours au plus un expéditeur connu. Un STOP s'applique toujours au bon contact.

**Why this priority**: c'est le bénéfice visible de la règle, et ce qui simplifie le transfert Meshtastic (025) et les webhooks (#83).

**Independent Test**: après la mise à jour d'une base qui avait `papa` et `mamie` au même numéro, un STOP reçu de ce numéro opte `papa` hors des SMS ; `bsms inbox` affiche `papa` comme expéditeur.

**Acceptance Scenarios**:

1. **Given** une base mise à jour, **When** un SMS arrive d'un numéro connu, **Then** l'expéditeur est ce contact, dans la ligne de commande comme dans la console.
2. **Given** un STOP reçu d'un numéro connu, **When** il est traité, **Then** il s'applique à ce contact.
3. **Given** l'aide et les messages, **When** on les lit, **Then** plus aucun ne parle d'expéditeur « ambigu ».

### Edge Cases

- Numéro local sans indicatif réglé (pays absent) : enregistré et comparé tel quel. Le même numéro écrit une fois en local et une fois en international fait deux valeurs distinctes ; seule la version internationale correspond aux SMS reçus, il n'y a donc pas d'ambiguïté.
- Import vCard : une fiche dont le numéro est déjà pris reste ignorée (« numéro déjà présent »). `--replace` ne remplace que le contact du même alias, jamais un autre contact qui a le numéro.
- Plus de deux contacts sur un numéro : tous fusionnés dans le plus ancien.
- Deux contacts créés au même instant : le plus petit identifiant interne départage.
- Identifiant client (unique) présent sur plusieurs contacts fusionnés : celui du gardé reste, les autres sont listés comme abandonnés. Présent seulement sur un doublon : repris.
- Alias d'un contact supprimé : il n'existe plus. Une commande qui l'utilise reçoit « contact inconnu » comme pour tout alias inexistant ; le message de mise à jour l'a nommé.
- Message de mise à jour : affiché une fois, sur la sortie d'erreur, quelle que soit la commande qui ouvre la base. Le détail (alias, valeurs abandonnées) est écrit dans un fichier de compte rendu privé à côté de la copie. Il n'est affiché en clair que si la sortie d'erreur est un terminal ; sinon (ex. `bsms serve` et ses logs), le message ne donne que les nombres et les chemins (constitution, principe II).
- E-mail vidé sur un contact : plusieurs contacts peuvent rester sans e-mail.
- Base de démo : aucun doublon dans les données fournies.
- Journal : un événement signale la fusion à la mise à jour, avec le nombre de contacts fusionnés, sans nom ni numéro.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: La base MUST garantir qu'aucun alias, aucun numéro et aucun e-mail renseigné (sans tenir compte de la casse) n'est porté par deux contacts : toute écriture qui créerait un doublon est rejetée par la base elle-même.
- **FR-002**: L'ajout d'un contact MUST être refusé (code 2) si son numéro normalisé est déjà celui d'un autre contact. Le message nomme ce contact et propose les commandes utiles.
- **FR-003**: La modification du numéro d'un contact MUST être refusée de la même façon. Une modification qui ne change pas le numéro reste possible. Les mêmes règles MUST valoir pour l'e-mail, comparé sans tenir compte de la casse.
- **FR-004**: Les mêmes refus MUST s'appliquer partout où un contact est créé ou modifié : ligne de commande, console, import vCard (déjà le cas pour le numéro ; une fiche dont l'e-mail est déjà pris est ignorée avec « e-mail déjà présent »). Un rejet venu de la base MUST être traduit dans le même message, jamais montré brut.
- **FR-005**: À la mise à jour, si des doublons existent, bsms MUST les fusionner avant de poser la contrainte, d'un seul bloc, pour chaque numéro partagé :
  - garder le contact le plus ancien (à égalité, le plus petit identifiant interne) ;
  - l'ajouter à tous les groupes des autres ;
  - compléter ses champs vides avec ceux des autres, dans l'ordre d'ancienneté ;
  - garder le refus de SMS s'il existe chez l'un d'eux (date la plus ancienne) ;
  - supprimer les autres.

  Puis, pour chaque e-mail encore porté par plusieurs contacts (numéros différents), le plus ancien le garde et il est retiré des autres.
- **FR-006**: Avant toute fusion, bsms MUST conserver une copie de la base d'avant, à côté d'elle, et en donner le chemin.
- **FR-007**: Après une fusion, bsms MUST écrire un compte rendu dans un fichier privé à côté de la copie, et afficher une fois un message. Le compte rendu liste les contacts gardés et supprimés (alias), les e-mails retirés et les valeurs abandonnées. Le message donne les nombres, le chemin de la copie et celui du compte rendu ; il ne montre le détail que sur un terminal. bsms MUST aussi journaliser l'événement, avec le nombre de contacts fusionnés seulement.
- **FR-008**: Si la mise à jour échoue, la base MUST rester dans son état d'avant, et bsms MUST le dire avec la cause.
- **FR-009**: L'historique des SMS envoyés et reçus et la file MUST rester inchangés par la fusion.
- **FR-010**: La notion d'expéditeur « ambigu » MUST disparaître : réception, STOP, boîte de réception et console identifient au plus un contact par numéro.
- **FR-011**: L'aide, le README et les notes de version MUST annoncer le changement de règle (la spec 003 permettait les doublons) et la fusion automatique à la mise à jour.

### Key Entities

- **Contact** : alias unique, numéro unique, e-mail unique s'il est renseigné, champs facultatifs, groupes, refus de SMS.
- **Compte rendu de fusion** : pour chaque numéro partagé, le contact gardé, les contacts supprimés et les valeurs abandonnées. Affiché une fois, non conservé en base.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Après la mise à jour, aucun doublon d'alias, de numéro ou d'e-mail ne peut être créé, quelle que soit l'interface (ligne de commande, console, import, écritures simultanées).
- **SC-002**: Une base avec doublons se met à jour en une seule ouverture, sans action de l'utilisateur, et ne perd aucun groupe ni refus de SMS.
- **SC-003**: Toute valeur non reprise lors d'une fusion figure dans le compte rendu, et la copie de la base d'avant permet de la retrouver.
- **SC-004**: Après la mise à jour, 100 % des SMS reçus d'un numéro connu sont attribués à un seul contact.

## Assumptions

- La règle vaut pour le numéro tel qu'il est enregistré, c'est-à-dire normalisé : format international quand le pays est réglé, sinon tel quel.
- Le contact le plus ancien est le meilleur choix par défaut pour le contact gardé. L'utilisateur peut ensuite corriger à la main, à l'aide du compte rendu et de la copie de la base.
- Un téléphone partagé se représente par un seul contact au nom commun. Les groupes restent le moyen de regrouper des personnes.
- Le transfert Meshtastic (025) pourra abandonner son refus des expéditeurs ambigus une fois rebasé sur cette feature.
- Hors périmètre : commande de fusion manuelle, détection de numéros proches mais différents (fautes de frappe), renormalisation des numéros locaux quand le pays est réglé après coup, fusion de groupes.
