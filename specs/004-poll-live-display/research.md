# Research: Affichage animé du traitement de la file

## R1 — Bibliothèque d'animation

- **Decision**: afficheur maison sur stderr : une goroutine redessine une ligne toutes les
  100 ms (`\r` + `ESC[2K`), curseur masqué (`ESC[?25l`) puis rétabli (`ESC[?25h`) ; styles,
  troncature (`MaxWidth`) et tableau du récapitulatif avec Lip Gloss v2 ; largeur avec
  `charmbracelet/x/term.GetSize`. Spinner « ⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏ ».
- **Rationale**: aucune nouvelle dépendance (principe V) ; une seule ligne à animer ; garde la
  main sur stdin/signaux (fang annule déjà le contexte sur SIGINT/SIGTERM).
- **Alternatives considered**: Bubble Tea (+ bubbles/spinner) : modèle Elm, met le terminal en
  mode brut et gère les signaux lui-même, conflit avec le contexte fang et les écritures de
  `--verbose` ; ~3 modules de plus pour une ligne. `huh/spinner` : bloque une action unique, pas
  une suite d'événements.

## R2 — Quand animer

- **Decision**: animé si `!--json && !--plain && TERM != "dumb" && stderr est un terminal`. Le
  récapitulatif va sur stdout : tableau si stdout est un terminal, sinon la ligne actuelle.
- **Rationale**: FR-001, FR-007, Q2 ; l'animation s'écrit où elle s'affiche.
- **Alternatives considered**: tester stdout : l'animation irait dans un pipe ; `NO_COLOR`
  pour désactiver : non, il ne retire que la couleur (FR-012).

## R3 — Publication de l'état par la passe

- **Decision**: `pass.status func(liveStatus)` optionnel, appelé avant la connexion, avant chaque
  envoi (`#n`, priorité, traités, total = traités + `countActive`), à la fin ; `watch` appelle
  `status` pour l'attente et le nouvel essai (`RetryAt` = maintenant + délai). L'afficheur ne
  stocke que le dernier état (mutex) : la passe n'attend jamais le rendu.
- **Rationale**: SC-004 ; même patron que `log` ; testable sans terminal.
- **Alternatives considered**: canal d'événements : risque de blocage ou de perte ; analyser les
  lignes `--verbose` : fragile.

## R4 — Lignes définitives et `--verbose`

- **Decision**: `liveDisplay.Println` efface la ligne animée, écrit la ligne, redessine ;
  `liveDisplay` fournit un `io.Writer` ligne à ligne pour `stepf` (`--verbose`). Événements :
  `HH:MM:SS  ✓ envoyé  #3 low`, `✗ rejeté`, `? résultat inconnu`, `⌛ expiré`,
  `⚠ connexion impossible … nouvel essai dans 4s`, `↻ téléphone de retour`, `▶ démarré`,
  `■ arrêté`. Même contenu que le journal brut, avec symbole, heure courte et couleur.
- **Rationale**: FR-004, FR-011 ; pas de contact (FR-006).

## R5 — Récapitulatif

- **Decision**: tableau à deux colonnes (RÉSULTAT, NOMBRE) : envoyés, rejetés, résultats
  inconnus, expirés, en attente, puis durée. Une passe : `passSummary` + durée ; `--watch` :
  cumul des événements de la session + `countActive` à l'arrêt. Hors terminal (stdout) : la ligne
  `file default : …` actuelle (une passe) ; rien de plus en `--watch` qu'aujourd'hui.
- **Rationale**: FR-005 ; principe V (résultat sur stdout) ; SC-003.

## R6 — Nettoyage

- **Decision**: `Stop()` en `defer` dans la commande : arrête la goroutine, efface la ligne,
  rétablit le curseur ; idempotent. Appelé avant que fang n'affiche l'erreur (le `RunE` rend la
  main après le `defer`).
- **Rationale**: FR-009, SC-005 ; fang transforme Ctrl-C/SIGTERM en annulation du contexte.

## R7 — Largeur et couleurs

- **Decision**: largeur relue à chaque rendu (`GetSize`, 80 par défaut) ; ligne tronquée avec
  « … » ; couleurs via `lipgloss.Fprint` (désactivées par `NO_COLOR`) ; spinner conservé sans
  couleur.
- **Rationale**: FR-012, cas limites (redimensionnement).
