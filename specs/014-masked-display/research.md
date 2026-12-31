# Research: Mode masqué

## R1 — Option et variable d'environnement

- **Decision**: option globale `--mask` (booléenne), dont la valeur par défaut vient de
  `BSMS_MASK`. Valeurs acceptées pour la variable : celles de `strconv.ParseBool` (`1`, `true`,
  `0`, `false`…) ; vide = désactivé ; autre valeur → erreur d'usage (code 2) « BSMS_MASK
  invalide ». `--mask=false` désactive le masquage pour une commande même si la variable est
  active.
- **Rationale**: suit les conventions existantes (`--json`, `--device` / `BSMS_DEVICE`) ; une
  seule action pour toute une séance (`export BSMS_MASK=1`, SC-002).
- **Alternatives considered**: `--demo` (confusion avec `bsms demo`) ; `--redact` (moins
  parlant en français) ; réglage en base `config set mask` (persistant, risque d'oubli après la
  démo, et la console ne doit pas écrire la base pour un réglage d'affichage).

## R2 — Où appliquer le masquage

- **Decision**: règles pures dans `mask.go` ; un type `display struct{ masked bool }` dont les
  méthodes (`label`, `lastName`, `number`, `email`, `secret`, `mac`, `text`, `recipient`)
  renvoient la valeur intacte quand `masked` est faux. `app`, le modèle de la console et le
  serveur web portent chacun un `display`. Chaque point d'affichage humain passe par ces
  méthodes : `smsRecipient`, `preview`, `contact list/show`, `group show`, confirmation d'envoi,
  `confirmGroupSend`, `devices`, `check`, console.
- **Filet de sécurité**: les messages d'erreur humains (errorHandler) et les causes
  d'événements du web passent par `scrubNumbers`, qui masque toute suite d'au moins 6 chiffres
  (avec « + » et espaces internes éventuels) selon R3. Les dates (4 chiffres au plus d'affilée),
  heures et identifiants `#id` ne sont pas touchés.
- **Rationale**: les tableaux lipgloss calculent les largeurs : masquer avant le rendu garde
  l'alignement ; un filtre global sur stdout casserait l'alignement et masquerait des valeurs
  légitimes. Les erreurs sont construites loin de l'affichage : le filet évite de modifier
  chaque constructeur d'erreur.
- **Alternatives considered**: `io.Writer` filtrant toute la sortie (alignement cassé, faux
  positifs) ; méthode `masked()` sur `contact` (oublie les destinataires de la file, qui ne
  sont pas des contacts).

## R3 — Masquage d'un numéro

- **Decision**:
  - Format international (`+…`) : l'indicatif est reconnu par la table UIT embarquée. Les
    indicatifs sont sans préfixe commun : 1 chiffre (`1`, `7`), 2 chiffres (`20`, `27`,
    `30`–`34`, `36`, `39`, `40`, `41`, `43`–`49`, `51`–`58`, `60`–`66`, `81`, `82`, `84`,
    `86`, `90`–`95`, `98`), sinon 3 chiffres. Résultat : `+<indicatif> •••• <2 derniers>`.
  - Numéro local ou court (sans « + ») : `•••• <2 derniers>`.
  - Moins de 3 chiffres après l'indicatif, ou valeur non numérique : `••••`.
  - Toujours 4 « • », quelle que soit la longueur (FR-005).
- **Rationale**: déterministe, sans dépendance (pas de libphonenumber) ; « +687 •••• 12 » est
  l'exemple de la spec.
- **Alternatives considered**: utiliser l'indicatif configuré (`config country`) seulement
  (faux pour les numéros étrangers) ; garder la longueur réelle (révèle le nombre de chiffres).

## R4 — Noms et texte

- **Decision**:
  - Nom affiché (`label`, qu'il vienne de `display_name` ou de « Prénom Nom ») : premier mot
    gardé, chaque mot suivant réduit à sa première lettre + « . » (« Marie Dupont » → « Marie
    D. »). Les mots sont séparés par des espaces ; un nom composé avec trait d'union compte pour
    un mot (« Martin-Dubois » → « M. »).
  - Nom de famille seul (champ de la fiche) : première lettre en majuscule de son premier mot
    significatif + « . » ; les particules en minuscules (`de`, `du`, `des`, `la`, `le`, `van`,
    `von`, `d'`) sont sautées (« de la Fontaine » → « F. »).
  - Si le label est l'alias (contact sans nom), il reste lisible (FR-007).
  - Texte de SMS : `[]rune` coupé à 20 + « … » ; la fonction `preview` existante fait déjà cette
    découpe pour les tableaux ; en mode masqué elle s'applique aussi aux affichages complets.
- **Rationale**: SC-006 (reconnaître par le prénom) ; découpe par rune = pas de caractère cassé.
  Les emojis composés (ZWJ) peuvent être coupés entre deux runes : acceptable, aucun octet
  invalide n'est produit.
- **Alternatives considered**: découpe par graphème (dépendance `uniseg` en direct : non
  justifiée).

## R5 — Console

- **Decision**: touche `m` (libre dans tous les modes) : bascule le masquage et re-rend la vue.
  Indicateur « ● masqué » dans l'en-tête, visible tant que le masquage est actif ; aide (`?`)
  mise à jour. En mode masqué, `a`, `e`, `x` (onglet contacts) n'ouvrent rien et affichent dans
  la ligne d'état : « Affichage masqué : appuie sur m pour l'enlever avant de modifier un
  contact. » La barre de filtre `/` reste disponible (le filtre porte sur les vraies valeurs).
- **Rationale**: FR-011, FR-012 ; « m » comme « masque », mnémonique.
- **Alternatives considered**: `ctrl+m` (= Entrée dans les terminaux) ; `M` (majuscule, moins
  découvrable).

## R6 — Avertissements

- **Decision**: au démarrage d'une commande, si `--mask` est actif :
  - avec `--json` : stderr « bsms: affichage masqué : la sortie JSON reste complète » ;
  - avec `--verbose` : stderr « bsms: affichage masqué : la trace --verbose reste complète » (les
    lignes d'étape qui citent l'adresse du téléphone la masquent ; la trace D-Bus brute non) ;
  - `serve` / `demo` : la ligne de démarrage précise « pages web masquées, API complète ».
  Pas d'avertissement sans `--mask`.
- **Rationale**: FR-009a ; transparence sur ce qui n'est pas masqué.
- **Alternatives considered**: refuser `--json` avec `--mask` (casse les scripts qui héritent de
  `BSMS_MASK`).

## R7 — Indicateur hors console (US4)

- **Decision**: `bsms version` et `bsms about` (sortie humaine) ajoutent la ligne « affichage
  masqué (--mask / BSMS_MASK) » quand le mode est actif ; le JSON de `version`/`about` gagne la
  clé `masked: true` uniquement quand il est actif (sortie inchangée sinon, FR-015). Pages web :
  badge « masqué » dans l'en-tête de `layout.html`.
- **Rationale**: US4 ; compatibilité ascendante du JSON.
- **Alternatives considered**: une ligne sur stderr à chaque commande (bruit à l'écran, gênant
  en démo).

## R8 — Web

- **Decision**: les pages actuelles n'affichent aucun nom ni numéro (identifiants `#id`,
  priorités, états) ; on transmet `display` au serveur pour l'indicateur, le filet
  `scrubNumbers` sur les causes d'événements et les futures pages (SMS reçus, 013). L'API
  (`/api/…`) n'utilise jamais `display`.
- **Rationale**: US3, FR-009a.
