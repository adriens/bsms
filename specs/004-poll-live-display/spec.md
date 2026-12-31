# Feature Specification: Affichage animé du traitement de la file

**Feature Branch**: `004-poll-live-display`

**Created**: 2026-12-31

**Status**: Draft

**Input**: User description: "une animation qui logge le poll de manière élégante : indicateur animé (attente, connexion, envoi), progression pendant une passe, récapitulatif en tableau à la fin ; journal inchangé hors terminal et avec --json"

## Clarifications

### Session 2026-12-31

- Q: L'affichage animé montre-t-il les destinataires (alias, numéro) ou seulement `#n` ? → A: Seulement `#n`, la priorité, l'état et la cause, sans contact, comme le journal actuel (principe II, sans amendement).
- Q: L'affichage animé est-il actif par défaut dans un terminal ? → A: Oui, par défaut dans un terminal ; `--plain` force le journal brut (pas de réglage persistant).

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Suivre une passe en direct (Priority: P1)

L'utilisateur lance `bsms queue poll` dans un terminal. Aujourd'hui, rien ne s'affiche pendant la
passe, puis une ligne de résumé apparaît à la fin. Désormais, il voit une ligne d'état animée qui indique l'étape en cours (connexion au téléphone, envoi du SMS #n),
une progression (« 2/5 ») et le temps écoulé. Chaque SMS traité laisse une ligne définitive
(envoyé, rejeté, résultat inconnu, expiré) au-dessus de la ligne animée. À la fin de la passe, un
récapitulatif en tableau donne le nombre de SMS par résultat et la durée.

**Why this priority**: c'est l'usage le plus courant (une passe lancée à la main) et la
demande directe : voir où en est l'envoi sans lire un journal brut.

**Independent Test**: mettre 3 SMS en file, lancer `bsms queue poll` dans un terminal avec un
téléphone simulé, observer la ligne animée, les 3 lignes définitives et le récapitulatif.

**Acceptance Scenarios**:

1. **Given** 3 SMS en file et un terminal, **When** l'utilisateur lance `bsms queue poll`,
   **Then** une ligne animée montre « connexion », puis « envoi #1 (1/3) », « envoi #2 (2/3) »…,
   chaque SMS laisse une ligne définitive, et un récapitulatif (envoyés, rejetés, inconnus,
   expirés, restants, durée) termine la sortie.
2. **Given** une file vide, **When** l'utilisateur lance `bsms queue poll`, **Then** aucune
   animation n'apparaît et le récapitulatif indique 0 partout.
3. **Given** un téléphone injoignable, **When** la passe s'arrête, **Then** la ligne définitive
   indique « connexion impossible » avec la cause, le récapitulatif compte les SMS restants et
   le code de sortie reste 4.
4. **Given** une passe en cours, **When** l'utilisateur fait Ctrl-C, **Then** l'animation
   s'arrête proprement (curseur rétabli, ligne animée effacée), le SMS en cours est traité comme
   aujourd'hui et le récapitulatif partiel s'affiche.

---

### User Story 2 - Surveiller la file en continu (Priority: P2)

L'utilisateur lance `bsms queue poll --watch` dans un terminal. Entre deux passes, la ligne
animée indique l'attente (« en attente de SMS », ou « téléphone injoignable, nouvel essai dans
8 s » avec un compte à rebours). Pendant une passe, elle se comporte comme en User Story 1. Les
événements (envoyé, rejeté, téléphone de retour…) s'empilent au-dessus, horodatés.

**Why this priority**: le mode continu tourne longtemps ; un état visible évite de se demander
si le programme est bloqué, mais ce mode sert surtout en service, hors terminal.

**Independent Test**: lancer `bsms queue poll --watch` avec un téléphone simulé injoignable,
voir le compte à rebours, rendre le téléphone joignable, voir « téléphone de retour » puis les
envois.

**Acceptance Scenarios**:

1. **Given** une file vide et un terminal, **When** l'utilisateur lance `queue poll --watch`,
   **Then** la ligne animée indique l'attente et le temps depuis le dernier événement.
2. **Given** un téléphone injoignable, **When** un nouvel essai est programmé, **Then** la ligne
   animée affiche un compte à rebours jusqu'au prochain essai, mis à jour au moins chaque seconde.
3. **Given** un SMS mis en file depuis un autre terminal, **When** le mode continu le prend,
   **Then** la ligne animée passe en « envoi » sans attendre la fin du compte à rebours, comme
   aujourd'hui.
4. **Given** le mode continu, **When** l'utilisateur fait Ctrl-C, **Then** l'affichage s'arrête
   proprement et le récapitulatif de la session (depuis le lancement) s'affiche.

---

### User Story 3 - Garder un journal stable pour les scripts et le service (Priority: P1)

Hors terminal (service systemd, redirection vers un fichier, pipe) ou avec `--json`, la sortie
reste exactement celle d'aujourd'hui : pour une passe, la ligne de résumé
(`file default : 2 envoyés, 0 rejeté, 0 inconnu, 0 expiré, 0 en attente`) sur la sortie standard ;
en continu, une ligne horodatée par événement sur la sortie d'erreur ; avec `--json`, l'objet
résumé ou les JSON Lines sur la sortie standard. L'utilisateur peut aussi forcer le journal brut dans un
terminal.

**Why this priority**: le service systemd et les scripts dépendent du format actuel ; casser le
journal serait une régression (principe V).

**Independent Test**: lancer `queue poll` avec la sortie redirigée vers un fichier et comparer au
format actuel ; lancer avec `--json` ; lancer dans un terminal avec l'option de journal brut.

**Acceptance Scenarios**:

1. **Given** les sorties redirigées vers des fichiers, **When** l'utilisateur lance
   `queue poll` puis `queue poll --watch`, **Then** les fichiers contiennent les mêmes lignes
   qu'avant la fonctionnalité, sans séquence d'échappement ni caractère d'animation.
2. **Given** `--json`, **When** l'utilisateur lance `queue poll --watch`, **Then** la sortie
   standard contient les mêmes JSON Lines qu'avant, et rien n'est animé.
3. **Given** un terminal, **When** l'utilisateur lance `queue poll --plain`, **Then** il obtient
   le journal brut actuel.
4. **Given** `--verbose` dans un terminal, **When** une passe s'exécute, **Then** les étapes
   détaillées s'affichent en lignes définitives au-dessus de la ligne animée, sans la casser.

---

### Edge Cases

- Terminal trop étroit : la ligne animée est tronquée à la largeur, jamais repliée sur deux
  lignes ; un redimensionnement est pris en compte.
- `NO_COLOR=1` ou terminal sans couleur : l'animation reste (caractères), sans couleur.
- `TERM=dumb` : journal brut, comme hors terminal.
- Sortie standard dans un terminal mais sortie d'erreur redirigée (ou l'inverse) : l'animation
  n'est utilisée que si la sortie où elle s'écrit est un terminal.
- Arrêt par SIGTERM (service lancé à la main dans un terminal) : même nettoyage que Ctrl-C.
- Passe très courte (< 100 ms) : pas de clignotement ; les lignes définitives et le récapitulatif
  suffisent.
- SMS urgent mis en file pendant une passe : il apparaît dans la progression (le total « n/N »
  est relu), comme l'ordre d'envoi aujourd'hui.
- Erreur inattendue (base illisible) : l'animation est effacée avant le message d'erreur.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: Quand la sortie d'erreur est un terminal (et ni `--json`, ni `--plain`, ni
  `TERM=dumb`), `queue poll` MUST afficher une ligne d'état animée unique, mise à jour sur place,
  au lieu du journal brut.
- **FR-002**: La ligne animée MUST indiquer l'étape en cours parmi : connexion au téléphone,
  envoi d'un SMS (identifiant `#n` et priorité), attente de SMS, attente avant nouvel essai
  (avec compte à rebours), arrêt en cours.
- **FR-003**: Pendant une passe, la ligne animée MUST montrer la progression « traités/total »
  et le temps écoulé depuis le début de la passe.
- **FR-004**: Chaque événement du journal actuel (envoyé, rejeté, résultat inconnu, expiré,
  connexion impossible, téléphone de retour, démarré, arrêté) MUST laisser une ligne définitive,
  horodatée, avec un symbole et une couleur par résultat, au-dessus de la ligne animée.
- **FR-005**: Quand l'affichage animé est actif, à la fin d'une passe (`queue poll`) ou à l'arrêt
  du mode continu, un récapitulatif MUST s'afficher sur la sortie standard : en tableau si elle est
  un terminal (envoyés, rejetés, résultats inconnus, expirés, restants en file, durée), sinon la
  ligne de résumé actuelle.
- **FR-006**: La ligne animée, les lignes définitives et le récapitulatif MUST NOT contenir de
  numéro, d'alias, de nom ni de texte de SMS (principe II : c'est la sortie de
  `queue poll --watch`) ; seuls l'identifiant `#n`, la priorité, l'état et la cause sont permis,
  dans un terminal comme hors terminal. Pour voir les destinataires : `bsms queue list`.
- **FR-007**: Hors terminal, avec `--json`, avec `--plain` ou avec `TERM=dumb`, la sortie MUST
  être identique à celle d'avant la fonctionnalité (même format, même flux).
- **FR-008**: L'affichage animé MUST être actif par défaut dans un terminal ; une option `--plain`
  MUST forcer le journal brut. Aucun réglage persistant n'est prévu.
- **FR-009**: À l'arrêt (fin normale, Ctrl-C, SIGTERM, erreur), l'affichage MUST effacer la
  ligne animée et rétablir le curseur avant toute autre sortie.
- **FR-010**: Les codes de sortie, l'ordre d'envoi, les nouvels essais et le traitement des
  résultats inconnus MUST rester inchangés ; l'affichage ne MUST pas ralentir les envois.
- **FR-011**: Avec `--verbose`, les étapes détaillées MUST s'afficher en lignes définitives
  sans corrompre la ligne animée.
- **FR-012**: L'animation MUST respecter `NO_COLOR` (pas de couleur) et la largeur du terminal
  (troncature, pas de repli).
- **FR-013**: Le README MUST décrire l'affichage animé, `--plain` et les cas où le journal brut
  est utilisé.

### Key Entities

- **Ligne d'état**: étape en cours, identifiant et priorité du SMS en cours, progression,
  temps écoulé ou compte à rebours ; éphémère, jamais enregistrée.
- **Récapitulatif**: compteurs par résultat sur la passe ou la session, nombre de SMS restants,
  durée.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Dans un terminal, l'utilisateur sait à tout moment ce que fait `queue poll` :
  la ligne d'état change au plus 1 s après chaque changement d'étape.
- **SC-002**: Le compte à rebours avant nouvel essai est exact à 1 s près.
- **SC-003**: Hors terminal et avec `--json`, la sortie d'une même séquence d'événements est
  identique octet pour octet à celle de la version précédente (hors horodatages).
- **SC-004**: Une passe de 10 SMS ne dure pas plus de 2 % de plus qu'en journal brut.
- **SC-005**: Après Ctrl-C ou SIGTERM, le terminal est rendu propre (curseur visible, aucune
  ligne animée résiduelle) dans 100 % des cas testés.
- **SC-006**: Aucune ligne affichée (animée, définitive ou récapitulatif) ne contient de numéro,
  d'alias ou de texte de SMS, vérifié par les tests.

## Assumptions

- L'animation et les lignes d'événements s'écrivent sur la sortie d'erreur, comme le journal
  actuel ; le récapitulatif est un résultat et va sur la sortie standard (principe V).
- Le service systemd (sortie vers le journal système, hors terminal) n'est pas affecté.
- `bsms send` (envoi immédiat, y compris à un groupe) n'est pas concerné par cette
  fonctionnalité ; il pourra réutiliser l'affichage plus tard.
- Le récapitulatif du mode continu couvre la session depuis le lancement de la commande.
- Une éventuelle nouvelle dépendance pour l'animation sera justifiée dans le plan (principe V).
