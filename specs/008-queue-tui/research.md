# Research: Console interactive de la file (`bsms tui`)

**Feature**: [spec.md](./spec.md) | **Plan**: [plan.md](./plan.md)

## R1 — Bibliothèque d'interface terminal

- **Decision**: `charm.land/bubbletea/v2` (v2.4.x), seule nouvelle dépendance directe. Les
  tableaux, le bandeau et les fenêtres de confirmation sont rendus avec `lipgloss/v2` (déjà
  utilisé) et les lignes existantes de `renderer` (`pendingRow`, `historyRow`, `dlqRow`) ; pas de
  `bubbles`.
- **Rationale**: le mode plein écran demande le mode brut, l'écran alternatif, le décodage des
  touches (flèches, Échap, Ctrl), le redimensionnement (SIGWINCH) et la restauration du terminal,
  y compris sur SIGTERM : environ un millier de lignes délicates à écrire et tester soi-même.
  Bubbletea fait partie de l'écosystème charm déjà présent (fang, lipgloss v2, ultraviolet,
  colorprofile sont déjà dans `go.sum`) : peu de code tiers en plus, même maintien. Son modèle
  Elm (`Update(msg) → (model, cmd)`, `View()`) se teste sans terminal (principe IV).
- **Alternatives considered**: ANSI à la main avec `charmbracelet/x/term` (déjà présent) : trop
  de code et de cas limites ; `tview`/`tcell` : autre pile, widgets non alignés sur lipgloss ;
  `bubbles/v2` (table, textinput, viewport) : inutile pour trois tableaux et une ligne de saisie,
  et rendrait le rendu moins proche de `queue list` ; `teatest` : version de pseudo-module,
  remplacé par des tests directs du modèle.

## R2 — Détection des changements en base (FR-004, SC-001)

- **Decision**: un tic toutes les 500 ms lit `PRAGMA data_version` sur la connexion du store et
  l'état de `serve`. La vue et les compteurs
  ne sont relus que si `data_version` a changé, si `serve` a changé, après une action de la
  console, ou au changement de vue ou de filtre. Le détail ouvert est relu de même.
- **Rationale**: `data_version` change à chaque commit d'une **autre** connexion (CLI, `serve`,
  autre console) ; il est quasi gratuit et local au fichier. Il doit être lu sur une connexion
  fixe : le store limite déjà son pool à une connexion (`SetMaxOpenConns(1)`), qui reste ouverte ;
  une `*sql.Conn` dédiée prise sur ce pool bloquerait toutes les autres requêtes. Si la connexion
  était rouverte, la valeur changerait et provoquerait au pire une relecture de trop. Les propres
  écritures de la console, et celles de la passe qu'elle lance sur le même store, ne le font pas
  varier : elles déclenchent la relecture explicitement (après l'action, à chaque évènement et à
  la fin de la passe). 500 ms laisse une marge large sous les 2 s de SC-001.
- **Alternatives considered**: relire la vue à chaque tic : coûteux avec 10 000 SMS
  d'historique ; `maxID` : ne voit pas les changements d'état ; inotify sur le WAL : fragile
  (checkpoint, plusieurs fichiers), dépendance de plateforme.

## R3 — Volume et filtre (SC-004, US2)

- **Decision**: la vue file charge tous les SMS en attente et en cours (ils sont peu nombreux par
  nature). Historique et DLQ chargent au plus 500 lignes, les plus récentes, et affichent
  « 500 sur N ». Le filtre `/` est appliqué en SQL (`LIKE` insensible à la casse sur le numéro,
  l'alias et le groupe), pour chercher aussi au-delà des 500 lignes. Nouvelle fonction du store :
  `queueView(kind, filter, limit) (rows, total)`.
- **Rationale**: affichage et rafraîchissement en temps constant quelle que soit la taille de
  l'historique ; la rétention (`BSMS_RETENTION`) borne déjà la base.
- **Alternatives considered**: pagination « page suivante » : plus de touches, sans besoin réel ;
  filtre en mémoire : manque les SMS au-delà de la fenêtre.

## R4 — Actions (FR-008, FR-010)

- **Decision**: les actions appellent les fonctions existantes du store, sans nouvelle règle :
  - annuler → `st.cancel(id)` (vue file, SMS en attente) ;
  - priorité → `st.setPriority(id, p)` (vue file, SMS en attente), choix low / high / urgent ;
  - rejouer → `st.replay(id, nil, échéance)` (vue DLQ), priorité d'origine, échéance par
    défaut de `queue replay` (`parseTTL("")`, 24 h) ;
  - effacer → `st.deleteSMS([id])` (vues historique et DLQ : SMS terminés, FR-008).
  Le message d'erreur du store (« #12 n'est pas en attente (état : envoyé) ») est affiché tel
  quel dans la ligne d'état.
- **Rationale**: chaque fonction applique déjà sa règle dans une requête conditionnelle
  (`UPDATE … WHERE state = 'pending'`, transaction pour le rejeu, `DELETE … state <> 'sending'`) :
  l'action est évaluée sur l'état réel au moment de l'exécution (FR-010), et les messages sont
  ceux de la CLI (FR-008).
- **Alternatives considered**: appeler les commandes `bsms queue` en sous-processus : lent,
  sortie à analyser ; dupliquer les règles dans la console : risque de divergence.

## R5 — Confirmations (FR-009, SC-003, principe III)

- **Decision**: toute action ouvre une fenêtre de confirmation qui rappelle l'action, le SMS
  (`#id`), le destinataire (numéro, alias, groupe et nom du contact s'il existe encore) et le
  texte abrégé. Confirmation simple : `o` (oui) ; tout autre touche ou Échap annule. Rejeu d'un
  SMS au **résultat inconnu** : avertissement « il a peut-être déjà été reçu : le rejouer peut
  envoyer un doublon » et confirmation renforcée : taper `oui` puis Entrée. Aucune action par
  défaut sur Entrée seule.
- **Rationale**: une touche suffit pour une action réversible ou sans envoi ; la saisie d'un mot
  évite un doublon par réflexe, comme l'exige le principe III.
- **Alternatives considered**: confirmation identique pour tout : trop faible pour un doublon ;
  interdire le rejeu des résultats inconnus : la CLI le permet, la console doit suivre (FR-008).

## R6 — Envoi depuis la console (FR-012, US4, principe VI)

- **Decision**: après un rejeu, si aucun `serve` avec envoi n'est détecté
  (`readServeState(st.path)` : absent ou `Poll=false`), la console lance une passe unique en
  arrière-plan avec la `pass` existante (`a.newPass(st, opts.timeout)`), comme `send --queue`.
  La touche `p` lance la même passe à la demande ; elle est refusée, avec la raison, si `serve`
  envoie déjà ou si une passe de la console est en cours. La passe publie sa progression
  (`pass.status`) et ses événements (`pass.log`) par messages bubbletea, affichés dans le bandeau
  et la ligne d'état ; `verbose` est nul (rien sur stdout/stderr, FR-011). Quitter pendant une
  passe demande confirmation, annule son contexte et attend sa fin, comme Ctrl-C sur
  `queue poll`.
- **Rationale**: réutilise la passe testée (verrou de transfert, `claimNext`, résultats
  inconnus jamais relancés) ; ne démarre jamais `serve` (principe I) ; un seul envoyeur grâce au
  verrou de transfert.
- **Alternatives considered**: boucle `watch` embarquée : écartée en clarification (Q1 → A) ;
  envoyer la requête à `serve` par HTTP : contraire à la décision B de 007.

## R7 — Cycle de vie du terminal (FR-002, FR-014, FR-015)

- **Decision**: `bsms tui` refuse (erreur d'usage, code 2) si stdin ou stdout n'est pas un
  terminal, avec `--json` ou avec `--verbose`, en proposant `bsms queue list` / `history` /
  `dlq`. Le programme bubbletea reçoit le contexte de la commande (`tea.WithContext`) : fang
  l'annule sur SIGINT/SIGTERM, bubbletea restaure alors le terminal. Écran alternatif ; en
  dessous de 80×24, seul un message « agrandis le terminal (80×24 minimum) » est affiché.
  La commande porte l'annotation `stepTimeout` : `--timeout` borne chaque étape d'une passe, pas
  la durée de la console.
- **Rationale**: une console sans terminal n'a pas de sens ; sans l'annotation, le délai global
  de 30 s fermerait la console.
- **Alternatives considered**: mode dégradé hors terminal : `queue list` le fait déjà.

## R8 — Couleurs et monochrome

- **Decision**: styles de `humanStyles(stdout)` (même détection de profil de couleurs que le
  reste de bsms) ; avec `TERM=dumb` ou `NO_COLOR`, monochrome, la sélection marquée par `>` et
  l'inversion vidéo.
- **Rationale**: lisible partout, cohérent avec `queue list`.

## R9 — Tests (principe IV, SC-006)

- **Decision**: le modèle (`tuiModel`) est testé en appelant `Update` avec des messages de
  touches, de taille et de tic, et en inspectant `View()` (contenu sans styles) et la base
  temporaire. Les passes utilisent `fakePhone` et un dossier de verrou temporaire. Le test de la
  commande vérifie le refus hors terminal (code 2) sans lancer bubbletea.
- **Rationale**: aucun terminal, téléphone ni vraie base ; tests rapides et déterministes
  (horloge `fakeClock`).
