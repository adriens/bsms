# Tasks: Mode masqué (affichage partiel des contacts pour démos et captures)

**Input**: Design documents from `specs/014-masked-display/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/cli.md, contracts/console-web.md, quickstart.md

**Tests**: demandés (principe IV ; SC-001, SC-003 et SC-004 vérifiés automatiquement) ; bases
temporaires, `fakePhone`, `httptest`, données fictives uniquement (+6870000xx, `example.nc`,
`CRM-0001`), jamais de vrai téléphone.

## Format: `[ID] [P?] [Story] Description`

---

## Phase 1: Setup

- [X] T001 Vérifier la base de départ : `task lint test` au vert sur la branche `014-masked-display`

---

## Phase 2: Foundational (bloquant)

**Purpose**: règles de masquage et réglage global, dont dépendent toutes les histoires.

- [X] T002 Créer mask.go : table des indicatifs UIT (research.md R3) et fonctions pures `maskNumber`, `maskLabel`, `maskLastName`, `maskEmail`, `maskSecret`, `maskMAC`, `maskText`, `scrubNumbers` selon les règles de data-model.md (`contact.label`, `contact.LastName`, `contact.Number`, `contact.Email`, `contact.ClientID`/`Organization`/`Title`/`Birthday`/`Note`, Texte de SMS, Adresse Bluetooth, Message d'erreur) ; caractère `•`, marqueur `•••`
- [X] T003 Dans mask.go, type `display struct{ masked bool }` et méthodes `label`, `lastName`, `number`, `email`, `secret`, `mac`, `text`, `recipient` (label + numéro), `scrub` : identité quand `masked` est faux (FR-015) ; `maskLabel` laisse l'alias intact quand le label est l'alias (FR-007)
- [X] T004 [P] Créer mask_test.go : tests table de chaque règle avec les exemples de data-model.md et les cas limites de la spec (indicatifs à 1, 2 et 3 chiffres, numéro local, court, < 3 chiffres, nom composé, particules, contact sans nom, texte de 20 et 21 runes avec accent et emoji, e-mail sans point, dates et `#id` non touchés par `scrubNumbers`) ; `display{false}` renvoie chaque valeur intacte
- [X] T005 Ajouter `mask bool` à `options` (output.go) et l'option globale `--mask` (défaut `BSMS_MASK`, `strconv.ParseBool`, vide = faux, invalide → usageError « BSMS_MASK invalide : … (1, true, 0 ou false) ») dans cli.go ; `app.display` initialisé depuis `opts.mask` avant l'exécution des commandes (research.md R1, data-model.md `options.mask`, `display.masked`)
- [X] T006 Tests du réglage dans cli_test.go : `BSMS_MASK=1`, vide, `--mask=false` qui l'emporte sur la variable, valeur invalide → code 2 et message en français

**Checkpoint**: `task lint test` au vert ; aucune sortie modifiée tant que `display` n'est utilisé nulle part.

---

## Phase 3: User Story 1 - Filmer une démo du CLI sans exposer ses contacts (Priority: P1) 🎯 MVP

**Goal**: toutes les sorties texte des commandes sont masquées en une seule action.

**Independent Test**: base fictive, `BSMS_MASK=1` puis `contact list`, `contact show`, `group show`, `queue list/history/dlq`, `send` : aucun nom de famille ni numéro complet ; sans le mode, sorties identiques.

### Tests

- [X] T007 [P] [US1] Tests dans contacts_cli_test.go : en mode masqué, `contact list`, `contact show` (tous les champs de data-model.md) et `group show` n'affichent ni « Dupont » ni « 687000012 », affichent « Marie D. », « +687 •••• 12 », « m•••@•••.nc », « ••• », alias et nom de groupe lisibles ; sans le mode, sortie identique à l'attendu actuel (SC-003)
- [X] T008 [P] [US1] Tests dans queue_test.go : `queue list`, `history`, `dlq`, `show` masqués (destinataire et texte coupé à 20 runes) ; non masqués inchangés
- [X] T009 [P] [US1] Tests dans cli_test.go : `send` à un contact en mode masqué → confirmation et résultat masqués (FR-014), `fakePhone` reçoit le numéro complet et le texte complet (SC-004, FR-002) ; `--json` en mode masqué → JSON complet sur stdout et avertissement sur stderr (FR-009a) ; erreur contenant un numéro (refus SMS, numéro invalide, contact introuvable) → numéro masqué ; `devices`/`check` → adresse masquée (FR-010)

### Implementation

- [X] T010 [US1] contacts_cli.go : `contact list` (colonnes NOM, NUMÉRO), `contact show` (nom affiché, nom de famille, numéro, e-mail, identifiant client, organisation, fonction, anniversaire, note) et `group show` via `a.display` (data-model.md `contact.label`, `contact.LastName`, `contact.Number`, `contact.Email`, `contact.ClientID`, `contact.Organization`, `contact.Title`, `contact.Birthday`, `contact.Note`)
- [X] T011 [US1] queue_cli.go : `smsRecipient` et `preview` reçoivent le `display` (renderer) ; `queue show` affiche le texte via `display.text` (data-model.md `queuedSMS.Number`, Texte de SMS)
- [X] T012 [US1] cli.go et wizard.go : ligne « destinataire : » de `send`, résumé d'envoi, `--dry-run` humain et `confirmGroupSend` via `display.recipient` (FR-014) ; `devices` et `check` via `display.mac` ; lignes `stepf` qui citent l'adresse du téléphone masquées
- [X] T013 [US1] output.go : dans `errorHandler`, message d'erreur humain (Fang et ligne « bsms: ») passé par `display.scrub` ; le JSON d'erreur reste complet
- [X] T014 [US1] cli.go : avertissements sur stderr en mode masqué avec `--json` et avec `--verbose` (research.md R6, contracts/cli.md)

**Checkpoint**: US1 complète, démontrable en CLI seule (MVP).

---

## Phase 4: User Story 2 - Masquer la console plein écran (Priority: P1)

**Goal**: console masquée, touche `m` de bascule, formulaires bloqués.

**Independent Test**: console sur données fictives, `m` bascule immédiatement ; `a`/`e`/`x` en mode masqué → message, aucun formulaire.

- [X] T015 [P] [US2] Tests dans tui_test.go et tui_contacts_test.go : état initial depuis `--mask` ; `m` bascule et l'en-tête affiche « ● masqué » ; onglets file/historique/DLQ et contacts sans « Dupont » ni « 687000012 » en mode masqué ; `a`, `e`, `x` en mode masqué → message de contracts/console-web.md, aucun formulaire ; `m` pendant une saisie (`/`, formulaire) tape la lettre au lieu de basculer
- [X] T016 [US2] tui.go : champ `display` du modèle initialisé depuis `app.display` ; touche `m` hors saisie → bascule et re-rendu ; aide `?` complétée (research.md R5)
- [X] T017 [US2] tui_view.go : indicateur « ● masqué » dans l'en-tête ; lignes de la file via le renderer masqué (T011)
- [X] T018 [US2] tui_contacts.go : liste et fiche des contacts via `display` ; `a`, `e`, `x` bloqués en mode masqué avec le message de la ligne d'état ; le filtre `/` porte sur les vraies valeurs

**Checkpoint**: US1 et US2 complètes.

---

## Phase 5: User Story 3 - Masquer le tableau de bord web (Priority: P2)

**Goal**: pages web masquées et badge, API complète.

**Independent Test**: `serve` masqué → badge et causes d'événements masquées ; API complète.

- [X] T019 [P] [US3] Tests dans web_test.go et api_test.go : serveur masqué → badge « masqué » dans les pages, cause d'événement contenant un numéro masquée ; serveur non masqué → pages identiques ; API (`/api/…`) identique masquée ou non
- [X] T020 [US3] serve.go et demo_cmd.go : `display` transmis au serveur web ; ligne de démarrage « pages web masquées, API complète » en mode masqué (contracts/console-web.md)
- [X] T021 [US3] web.go, web/ui/layout.html, web/ui/style.css : champ `Masked` dans les données de page, badge « masqué » dans l'en-tête, `display.scrub` sur `feedItem.Cause` (research.md R8)

---

## Phase 6: User Story 4 - Comprendre qu'on est en mode masqué (Priority: P3)

**Goal**: l'utilisateur peut vérifier que le mode est actif.

- [X] T022 [P] [US4] Tests dans about_test.go (ou cli_test.go) : `version` et `about` en mode masqué → ligne « affichage masqué (--mask / BSMS_MASK) » et JSON `"masked": true` ; sans le mode → sorties et JSON identiques (pas de clé `masked`)
- [X] T023 [US4] about.go : ligne humaine et clé JSON `masked` (omise si faux) dans `version` et `about` (research.md R7)

---

## Phase 7: Polish & Cross-Cutting

- [X] T024 [P] README.md : section « Mode masqué (démos, captures) » : `--mask`, `BSMS_MASK`, exemples fictifs, touche `m`, JSON/API complets, conseil d'utiliser des alias en démo
- [X] T025 Relecture des affichages restants (`grep` de `.Number`, `label()`, `Text` dans les fichiers non-test) : chaque affichage humain passe par `display` ; aucun ajout dans les journaux `slog` (FR-016)
- [X] T026 Dérouler quickstart.md ; `task lint && task test build && go test -race ./...` au vert

---

## Dependencies & Execution Order

- Setup (T001) → Foundational (T002–T006) → US1 (T007–T014) → US2 (T015–T018) → US3 (T019–T021) → US4 (T022–T023) → Polish (T024–T026).
- US2 dépend de T011 (renderer masqué) ; US3 et US4 ne dépendent que de la fondation.
- Même fichier = séquentiel : cli.go (T005, T012, T014), queue_cli.go (T011), tui*.go (T016–T018).

## Parallel Opportunities

- T004 en parallèle de T005 (fichiers différents).
- Tests T007, T008, T009 en parallèle ; puis T010, T011, T013 en parallèle (fichiers distincts), T012 et T014 à la suite (cli.go).
- Après US1 : US3 (T019–T021) et US4 (T022–T023) en parallèle de US2.
- T024 en parallèle de tout.

## Implementation Strategy

1. MVP : fondation + US1 → démo CLI possible.
2. US2 (console, la partie la plus visuelle de la démo).
3. US3 puis US4.
4. Polish, quickstart, PR.
