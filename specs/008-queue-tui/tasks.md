---

description: "Tâches d'implémentation de la console bsms tui"
---

# Tasks: Console interactive de la file (`bsms tui`, façon k9s)

**Input**: Design documents from `specs/008-queue-tui/`

**Prerequisites**: [plan.md](./plan.md), [spec.md](./spec.md), [research.md](./research.md),
[data-model.md](./data-model.md), [contracts/cli.md](./contracts/cli.md),
[quickstart.md](./quickstart.md)

**Tests**: inclus — SC-006 et le principe IV exigent des tests automatiques sans terminal,
téléphone ni vraie base (R9). Chaque histoire écrit ses tests avant son code.

**Organization**: tâches groupées par histoire utilisateur ; fichiers à la racine du dépôt
(projet Go mono-paquet).

## Format: `[ID] [P?] [Story] Description`

- **[P]** : parallélisable (fichier différent, aucune dépendance sur une tâche inachevée)
- **[Story]** : histoire servie (US1–US4)

---

## Phase 1: Setup

**Purpose**: dépendance et squelette

- [X] T001 Ajouter `charm.land/bubbletea/v2` (v2.4.x, R1) avec `go get charm.land/bubbletea/v2@latest` puis `go mod tidy` ; vérifier `CGO_ENABLED=0 go build ./...` dans go.mod / go.sum
- [X] T002 Créer tui.go (type `tuiModel` vide implémentant `tea.Model`, `newTUICmd(a *app)` avec `Use: "tui"`, aide courte et longue décrivant vues et touches selon contracts/cli.md, annotation `stepTimeout`) et l'enregistrer dans `newRootCmd` en cli.go

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: lectures du store et ossature du modèle, nécessaires à toutes les histoires

**⚠️ CRITICAL**: aucune histoire avant la fin de cette phase

- [X] T003 [P] Tests de `queueView`, `stateCounts`, `messageIDOf`, `dataVersion` dans store_test.go : ordre de la vue file (sending d'abord, puis priorité, ancienneté), limite et total pour history/dlq, filtre insensible à la casse sur numéro/alias/groupe, compteurs par état, message_id nul pour un SMS de la CLI, `data_version` qui change après un commit d'une autre connexion et pas après une lecture
- [X] T004 Implémenter dans store.go `queueView(kind, filter, limit) ([]queuedSMS, int, error)` (data-model.md, tuiView.kind, tuiView.rows, tuiView.total, tuiView.filter), `stateCounts()` (data-model.md, tuiHeader.compteurs), `messageIDOf(id)` et `dataVersion()` (R2) ; faire passer T003
- [X] T005 Rendre la détection de terminal utilisable pour stdin dans live.go (variable remplaçable par les tests, comme `isTTY`, acceptant un `io.Reader`/`any` avec `Fd()`)
- [X] T006 Ossature du modèle dans tui.go : champs vue courante et vues par type (data-model.md, tuiView.kind, tuiView.rows, tuiView.total, tuiView.filter, tuiView.cursor, tuiView.offset), bandeau (data-model.md, tuiHeader.traitement, tuiHeader.compteurs), taille du terminal, ligne d'état, horloge `st.now` ; message interne `tuiTickMsg` (chargements synchrones, la première lecture dans le constructeur pour qu'une erreur de base donne le code 1) ; `Init` qui arme le tic de 500 ms
- [X] T007 [P] Helpers de test dans tui_test.go : base temporaire avec `fakeClock`, `newTestTUI(t, …)` qui construit le modèle sans programme bubbletea, `press(m, keys…)` qui envoie des `tea.KeyPressMsg`, `resize(m, w, h)`, `tick(m)`, `screen(m)` qui renvoie `View()` sans séquences ANSI, `enqueueN` pour créer des SMS aux numéros fictifs +687000001…

**Checkpoint**: lectures du store testées, modèle constructible en test

---

## Phase 3: User Story 1 - Suivre la file en direct (Priority: P1) 🎯 MVP

**Goal**: `bsms tui` affiche la file en attente, le bandeau et ses compteurs, se met à jour seul,
se ferme proprement ; refuse hors terminal.

**Independent Test**: base jetable ; mettre un SMS en file depuis une autre connexion → visible
après un tic sans touche ; `q` → fin ; hors terminal → code 2 (quickstart 1–3, 14).

### Tests for User Story 1

- [X] T008 [P] [US1] Tests de commande dans tui_test.go : `bsms tui` avec stdin ou stdout non terminal → code 2 et message proposant `bsms queue list` ; `--json` → code 2 en JSON ; `--verbose` → code 2 ; base d'un schéma plus récent → code 1 (contracts/cli.md, Refus)
- [X] T009 [P] [US1] Tests du modèle dans tui_test.go : ouverture → SMS triés comme `queue list` (#urgent avant #low) et compteurs du bandeau ; SMS ajouté puis envoyé/annulé par une autre connexion → visible après un tic (SC-001) ; aucun rechargement si `data_version` inchangé ; bandeau « serve (envoi) / serve (sans envoi) / aucun » selon un fichier d'état de serve tenu par un verrou de test ; `q` et Ctrl-C → `tea.Quit` ; taille < 80×24 → message d'agrandissement ; texte avec emoji et retour à la ligne aligné sur une ligne

### Implementation for User Story 1

- [X] T010 [US1] Dans `newTUICmd` (tui.go) : refus hors terminal / `--json` / `--verbose` en `usageError` (contracts/cli.md, Refus), ouverture du store, `tea.NewProgram(model, tea.WithContext(cmd.Context()), tea.WithInput(a.stdin), tea.WithOutput(a.stdout))`, écran alternatif ; erreurs de base → code 1 ; aucune écriture sur stdout/stderr hors du programme (FR-011)
- [X] T011 [US1] Dans tui.go : tic de 500 ms qui lit `dataVersion` et `readServeState(st.path)`, recharge vue et compteurs seulement en cas de changement (R2, data-model.md, tuiHeader.traitement) ; sélection qui suit l'`id` après rechargement (data-model.md, tuiView.cursor)
- [X] T012 [US1] Créer tui_view.go : bandeau (base, file, traitement, compteurs, filtre), tableau de la vue file avec `pendingHeaders`/`renderer.pendingRow` existants tronqués à la largeur, ligne de sélection (`>` + inversion), position n/N, ligne d'état et rappel des touches, message « agrandis le terminal (80×24 minimum) » ; styles `humanStyles(stdout)`, monochrome lisible (R8)
- [X] T013 [US1] Fermeture dans tui.go : `q`, Ctrl-C et annulation du contexte (SIGTERM via fang) → `tea.Quit`, code 0 ; erreur de lecture en cours d'exécution → ligne d'état, pas de plantage

**Checkpoint**: MVP utilisable : suivi en direct de la file

---

## Phase 4: User Story 2 - Naviguer, filtrer, voir le détail (Priority: P1)

**Goal**: vues file / historique / DLQ par `:` ou `1`/`2`/`3`, navigation clavier, filtre `/`,
détail, aide `?`.

**Independent Test**: base avec des SMS dans chaque état : chaque vue montre les bons SMS, le
filtre réduit la liste, le détail montre le texte complet (quickstart 4–5).

### Tests for User Story 2

- [X] T014 [P] [US2] Tests du modèle dans tui_test.go : `:dlq`, `:history`, `:hist`, `:file`, `:queue`, `1`/`2`/`3` changent de vue avec les colonnes de `queue history`/`queue dlq` ; commande inconnue signalée ; `:q` quitte ; `j`/`k`/flèches/`g`/`G`/PgUp/PgDn bornés et sélection visible ; « 500 sur N » au-delà de la limite ; `/famille` Entrée filtre (aussi au-delà des 500), filtre dans le bandeau, Échap l'efface ; Entrée → détail complet (nom du contact, groupe, message API, rejeu de/rejoué en) mis à jour au tic ; Échap revient ; `?` affiche l'aide de la vue

### Implementation for User Story 2

- [X] T015 [US2] Dans tui.go : modes d'écran liste / détail et superpositions filtre, commande, aide (data-model.md, Mode d'écran) ; saisie `:` et `/` (Entrée valide, Échap annule, Backspace) ; changement de vue avec filtre conservé par vue (data-model.md, tuiView.filter) ; navigation et défilement (data-model.md, tuiView.cursor, tuiView.offset)
- [X] T016 [US2] Dans tui_view.go : tableaux historique et DLQ (`historyHeaders`/`historyRow`, `dlqHeaders`/`dlqRow`), « n sur N » (data-model.md, tuiView.total), détail d'un SMS selon contracts/cli.md (Détail) avec `messageIDOf` et `getContact(alias)` pour le nom, aide des touches par vue

**Checkpoint**: US1 + US2 : console de consultation complète

---

## Phase 5: User Story 3 - Agir sur un SMS (Priority: P2)

**Goal**: annuler, priorité, rejouer, effacer, avec confirmations ; passe immédiate après un rejeu
sans `serve` qui envoie.

**Independent Test**: base jetable : annuler confirmé → « annulé » ; refus de confirmation → rien ;
rejeu → nouveau SMS en attente et passe lancée (quickstart 6–10, 12).

### Tests for User Story 3

- [X] T017 [P] [US3] Tests du modèle dans tui_test.go : `c` sur un SMS en attente → confirmation avec numéro, alias et nom ; `n`/Échap → rien ; `o` → « #n annulé » ; SMS annulé par une autre connexion entre l'affichage et `o` → refus « n'est pas en attente (état : annulé) » sans modification (FR-010) ; `o` puis `l`/`h`/`u` puis `o` → priorité changée et ordre mis à jour ; `r` hors DLQ ou `c` hors vue file → raison dans la ligne d'état ; `Ctrl-D` sur un SMS terminé → effacé ; `Ctrl-D` dans la vue file → refusé
- [X] T018 [P] [US3] Tests du rejeu dans tui_test.go : `r` `o` sur un SMS rejeté → nouveau SMS lié, et passe lancée avec `fakePhone` (SMS envoyé) quand aucun serve n'envoie ; pas de passe quand un serve avec envoi est détecté ; SMS au résultat inconnu : avertissement de doublon, `o` seul et Entrée seule sans effet, `oui` Entrée rejoue (SC-003) ; aucune sortie sur stdout/stderr pendant la passe

### Implementation for User Story 3

- [X] T019 [US3] Dans tui.go : actions (data-model.md, tuiAction.kind, tuiAction.sms, tuiAction.priority) disponibles selon la vue, demande → confirmation → exécution par `st.cancel`, `st.setPriority`, `st.replay(id, nil, parseTTL(""))`, `st.deleteSMS([]int64{id})` (R4) ; message de résultat ou erreur du store dans la ligne d'état ; rechargement immédiat après l'action
- [X] T020 [US3] Dans tui.go : confirmation renforcée pour le rejeu d'un SMS `unknown` (data-model.md, tuiAction.reinforced, tuiAction.input : seule la saisie exacte `oui` puis Entrée confirme, R5)
- [X] T021 [US3] Dans tui.go : passe en arrière-plan (data-model.md, tuiPass.running, tuiPass.cancel, tuiPass.status, tuiPass.summary) avec `a.newPass(st, a.opts.timeout)`, `verbose` nul, `status`/`log` relayés au programme par messages (`passStatusMsg`, `passDoneMsg`) ; lancée après un rejeu si `readServeState` ne montre pas de serve avec envoi (R6, FR-012)
- [X] T022 [US3] Dans tui_view.go : fenêtres de confirmation et de choix de priorité selon contracts/cli.md (Confirmations), progression de la passe dans le bandeau et résumé dans la ligne d'état

**Checkpoint**: US1–US3 : gestion de la file

---

## Phase 6: User Story 4 - Lancer le traitement depuis la console (Priority: P3)

**Goal**: touche `p` pour une passe à la demande ; refus si `serve` envoie ou si une passe tourne.

**Independent Test**: faux téléphone, pas de serve : `p` envoie les SMS en attente ; serve avec
envoi détecté : `p` refusé avec la raison (quickstart 11).

### Tests for User Story 4

- [X] T023 [P] [US4] Tests du modèle dans tui_test.go : `p` sans serve → passe, SMS envoyés avec `fakePhone`, résumé affiché ; `p` pendant une passe → refus ; `p` avec serve avec envoi → « bsms serve envoie déjà la file » ; `q` pendant une passe → confirmation, `o` annule le contexte et attend la fin avant `tea.Quit`, autre touche → reste

### Implementation for User Story 4

- [X] T024 [US4] Dans tui.go : touche `p` réutilisant la passe de T021 avec ses refus ; confirmation de sortie pendant une passe (data-model.md, tuiPass.running, tuiPass.cancel) qui attend `passDoneMsg` avant de quitter

**Checkpoint**: toutes les histoires fonctionnelles

---

## Phase 7: Polish & Cross-Cutting Concerns

- [X] T025 [P] README.md : section « Console (bsms tui) » (vues, touches, confirmations, passe, refus hors terminal, `--timeout`) avec un aperçu texte aux numéros fictifs ; mention dans la liste des commandes ; FR-016
- [X] T026 [P] Test de performance dans tui_test.go : 10 000 SMS en historique, changement de vue, filtre et tic de rechargement sous 100 ms chacun (SC-004)
- [X] T027 Vérifier `gofmt -l .` vide, `go vet ./...`, `go test ./...` et `task lint test build`
- [X] T028 Dérouler quickstart.md dans un vrai terminal avec base jetable et faux téléphone ; corriger les écarts ; vérifier le terminal après `q` et après `kill -TERM`
- [X] T029 Revue de code (agent code-review) des changements de la branche, correction des bugs trouvés, puis commit `feat(008): console bsms tui` avec toutes les tâches cochées

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)** → **Foundational (Phase 2)** → histoires
- **US1 (Phase 3)** : après Phase 2 ; MVP
- **US2 (Phase 4)** : après US1 (même modèle et même rendu)
- **US3 (Phase 5)** : après US2 (actions depuis les vues historique/DLQ et le détail)
- **US4 (Phase 6)** : après US3 (réutilise la passe de T021)
- **Polish (Phase 7)** : après les histoires voulues

### Within Each User Story

- Tests d'abord (doivent échouer), puis tui.go, puis tui_view.go
- tui.go et tui_view.go sont partagés : les tâches d'implémentation d'une même histoire sont
  séquentielles

### Parallel Opportunities

- T003 (store_test.go) ∥ T005 (live.go) ∥ T007 (tui_test.go) ; T004 après T003
- Dans chaque histoire, les tâches de tests [P] peuvent s'écrire ensemble (T008 ∥ T009, T017 ∥ T018)
- T025 (README) ∥ T026 (test de performance)

## Parallel Example: User Story 1

```text
Task: "T008 [US1] Tests de commande (refus hors terminal, --json, --verbose) dans tui_test.go"
Task: "T009 [US1] Tests du modèle (tri, tic, bandeau, q, petite taille) dans tui_test.go"
```

## Parallel Example: User Story 3

```text
Task: "T017 [US3] Tests annuler / priorité / effacer / refus sur état réel dans tui_test.go"
Task: "T018 [US3] Tests du rejeu, confirmation renforcée et passe après rejeu dans tui_test.go"
```

## Implementation Strategy

### MVP First (User Story 1)

1. Phases 1 et 2
2. Phase 3 (US1) → valider quickstart 1–3 et 14 → console de suivi utilisable

### Incremental Delivery

1. + US2 → consultation complète (vues, filtre, détail)
2. + US3 → gestion (actions, confirmations, passe après rejeu)
3. + US4 → passe à la demande
4. Polish → README, performance, quickstart, revue, commit, PR, tag v0.8.0
