# Research: Carnet et groupes dans la console

## R1. Onglets dans la console existante

- **Decision**: ajouter les vues `contacts` et `groups` au `tuiModel` de 008 (touches `4`, `5`,
  commandes `:contacts`/`:contact`, `:groups`/`:group`), avec les mêmes en-tête, barre d'onglets,
  ligne d'état, filtre `/`, défilement et confirmations. `tuiView` garde ses champs communs
  (cellules, largeurs, curseur, décalage, filtre, total) et reçoit `contacts []contact` et
  `groups []group` à côté de `rows []queuedSMS` ; `len()` et `reload` aiguillent selon `kind`.
- **Rationale**: clarification Q1 ; réutilise `scroll`, `line`, `listLines`, `dropEmptyColumns`.
- **Alternatives considered**: second programme bubbletea (refusé par Q1) ; vue générique
  `tuiView[T]` (lourd pour 3 types, et le modèle stocke des vues hétérogènes).

## R2. Touches par onglet

- **Decision**: les touches globales restent globales (`q`, `:`, `?`, `p` passe, `1`–`5`, `/`,
  navigation). Les touches d'action dépendent de l'onglet :
  - file/historique/DLQ : `c`, `o`, `r`, Suppr/Ctrl-D inchangés ;
  - contacts : `a` ajouter, `e` modifier, `x` refus des SMS (marquer/lever), Suppr/Ctrl-D
    supprimer, Entrée fiche ;
  - groupes : `a` créer, `e` renommer, Suppr/Ctrl-D supprimer, Entrée membres ; dans les membres,
    Espace coche/décoche, `/` filtre, Échap retour.
  Une touche d'action d'un autre onglet affiche « sans effet dans l'onglet contacts » (état).
- **Rationale**: `o` (priorité) et `r` (rejeu) n'ont pas de sens sur un contact ; `x` ne heurte ni
  la confirmation « o » ni une touche existante ; `a`/`e` sont les conventions des consoles.
- **Alternatives considered**: `o` pour opt-out (confusion avec la confirmation « o » et la
  priorité) ; `r` pour refus (rejeu dans la DLQ).

## R3. Saisie de texte sans dépendance

- **Decision**: une saisie maison d'une ligne (`tuiInput` : runes + position du curseur) :
  caractères imprimables (filtrés par `cleanText`), ←/→, Début/Fin (Ctrl-A/Ctrl-E), Retour
  arrière, Suppr, Ctrl-U (vider la ligne). Collage par `tea.PasteMsg` traité comme une frappe
  (retours à la ligne retirés).
- **Rationale**: principe V (pas de dépendance) ; le filtre de 008 fait déjà une saisie simple ;
  `charm.land/bubbles/v2` apporterait une dépendance pour un seul composant.
- **Alternatives considered**: `bubbles/textinput` (dépendance), `huh` (formulaires complets mais
  dépendance lourde et rendu propre difficile à intégrer à l'en-tête).

## R4. Note sur plusieurs lignes

- **Decision**: le champ note du formulaire est une ligne ; une note existante sur plusieurs
  lignes s'affiche avec `⏎` à la place des retours ; tant que le champ n'est pas modifié, elle
  est conservée telle quelle (seuls les champs changés sont écrits, R5). Modifiée, elle est
  enregistrée sur une ligne.
- **Rationale**: éditeur multiligne coûteux pour un cas rare ; `bsms contact edit --note` reste
  possible.

## R5. Formulaire : validation et écriture

- **Decision**:
  - à chaque frappe, le champ est validé avec la règle du CLI : `validAlias`,
    `normalizeContactNumber(…, country)` (aperçu `→ +687000001` et avertissement sans indicatif),
    `fieldRules(now)` pour les autres champs ; l'erreur s'affiche sous le champ ;
  - les règles d'unicité (alias partagé avec les groupes via `checkFree`, identifiant client via
    `checkClientIDFree`) sont vérifiées en quittant le champ et à l'enregistrement ;
  - Ctrl-S enregistre si aucun champ n'est en erreur : ajout par `addContact(in, nil)`, édition
    par `updateContact(aliasInitial, in)` où `in` ne contient que les champs changés (valeur vide
    → effacement, comme `--champ ""`) ; l'erreur renvoyée par la base (course avec une autre
    commande) s'affiche sur le champ concerné ou dans la ligne d'état, le formulaire reste ouvert ;
  - nom affiché vide : aperçu calculé comme `contact.label()` (prénom + nom, sinon alias).
- **Rationale**: SC-003 (mêmes règles, mêmes messages) et FR-008 (seuls les champs changés) ;
  `updateContact` relit l'état actuel dans sa transaction, ce qui couvre l'édition concurrente.
- **Alternatives considered**: valider seulement à l'enregistrement (retour tardif, contraire à
  FR-006).

## R6. Rafraîchissement et écritures de la console

- **Decision**: le tick de 500 ms et `PRAGMA data_version` (008) détectent les écritures des
  autres processus ; les écritures de la console passent par sa propre connexion, que
  `data_version` ne voit pas : chaque action réussie recharge explicitement l'onglet et les
  compteurs. Pendant un formulaire, le rechargement met à jour la liste dessous sans toucher aux
  valeurs saisies ; si le contact édité a disparu, l'état l'indique et l'enregistrement échoue
  proprement (« contact introuvable »), sans créer de contact.
- **Rationale**: FR-013, SC-006 (< 2 s) avec le mécanisme existant.

## R7. Compteurs de l'en-tête

- **Decision**: dans les onglets contacts et groupes, la ligne « compteurs » montre
  `N contacts · R refus · G groupes` (au lieu des états des SMS) ; ces nombres viennent du
  chargement de l'onglet (liste non filtrée comptée par une requête `COUNT`).
- **Rationale**: US1 scénario 1 ; garde l'en-tête sur 3 lignes.

## R8. Interruption et sortie

- **Decision**: Échap sur un formulaire modifié demande « abandonner les changements ? o/N » ;
  Ctrl-C pendant un formulaire modifié demande « abandonner la saisie et quitter ? o/N », toute
  autre touche revient au formulaire ; SIGTERM et fermeture du terminal quittent sans rien écrire.
  Aucune écriture n'a lieu avant Ctrl-S.
- **Rationale**: FR-009, SC-004.

## R9. `bsms contact console`

- **Decision**: sous-commande `console` (alias `tui`) de `bsms contact` qui appelle
  `runTUI(ctx, st, viewContacts)` ; mêmes refus que `bsms console` (`--verbose`, `--json`, hors
  terminal) avec un message qui cite `bsms contact add`, `edit`, `rm` et `bsms group`.
  `runTUI` prend l'onglet de départ ; `bsms console` part toujours de la file.
- **Rationale**: clarification Q1 ; FR-016.

## R10. Membres d'un groupe

- **Decision**: Entrée sur un groupe ouvre l'écran des membres : tous les contacts (ordre du
  carnet) avec `[x]`/`[ ]`, filtre `/` ; Espace appelle `changeMembers(groupe, [alias], ajout)`
  immédiatement puis recharge. Pas de confirmation (action réversible).
- **Rationale**: US5 scénario 2, clarification Q3 (seul traitement par lot).
