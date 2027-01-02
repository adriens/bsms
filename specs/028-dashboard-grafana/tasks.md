---
description: "Tâches : tableau de bord façon Grafana (028, #80)"
---

# Tasks: Tableau de bord façon Grafana

**Input**: `specs/028-dashboard-grafana/` (plan.md, spec.md, research.md, data-model.md, contracts/, quickstart.md)

**Tests**: demandés par la spec (SC-005, SC-006 « vérifié automatiquement ») et par la constitution (qualité) : tests écrits avant le code de chaque rangée.

**Organisation**: par récit utilisateur ; paquet `main` unique à la racine (plan.md).

## Format : `[ID] [P?] [Story] Description`

- **[P]** : parallélisable (fichier différent, aucune dépendance en cours)
- **[Story]** : US1 à US5 (spec.md)

---

## Phase 1: Setup

- [ ] T001 Créer la branche `028-dashboard-grafana` depuis `origin/main` dans un worktree `/tmp/bsms-028` ; `GOTMPDIR=~/.cache/gotmp go test ./...` vert avant tout changement

---

## Phase 2: Foundational (bloquant)

**But** : périodes, intervalles, géométrie SVG et layout sombre, dont dépendent toutes les rangées.

- [ ] T002 Tests des périodes dans `metrics_test.go` : 5 valeurs et repli `24h` (data-model.md `period.Name`), pas et nombre (`period.Step`, `period.Count`), libellés (`period.Label`), alignement local y compris fuseau à +10:30 et passage à l'heure d'été (`period.start`), période précédente de même durée
- [ ] T003 Remplacer `period24h`/`period7d`/`parsePeriod` par le type `period` dans `metrics.go` selon data-model.md `period.Name`, `period.Step`, `period.Count`, `period.Label` et research R4 ; `buckets()` aligné par `time.Date`, intervalles commençant à data-model.md `bucket.Start` ; `activity()` garde ses champs, avec data-model.md `activity.Period` (type `period`, nom conservé dans le JSON) ; T002 vert
- [ ] T004 Étendre `bucket` dans `metrics.go` : `Sent`, `Rejected`, `Unknown`, `Expired` séparés et `Failed()` (data-model.md `bucket.Sent`, `bucket.Rejected`, `bucket.Unknown`, `bucket.Expired`, `bucket.Failed`) ; adapter l'histogramme existant de `web.go` pour qu'il compile et que `web_test.go` reste vert
- [ ] T005 [P] Tests de géométrie dans `charts_test.go` (nouveau) : polyline et aire d'une série, échelle `Max ≥ 1` et `Empty` (data-model.md `timeSeries.Max`), graduations locales (`timeSeries.Ticks`), zones de survol (`timeSeries.Hits`), sparkline 120×28, coordonnées arrondies
- [ ] T006 [P] Créer `charts.go` : fonctions pures `sparkline`, `timeSeries` (data-model.md `timeSeries.Series`, `timeSeries.Ticks`, `timeSeries.Hits`, `timeSeries.Max`) renvoyant des données pour les gabarits, sans HTML construit à la main ni `style=""` (research R1, contracts/http.md CSP) ; T005 vert
- [ ] T007 [P] Thème sombre par défaut dans `web/ui/style.css` : variables CSS `[data-theme=dark]` (défaut, fond `#111217`, panneaux `#181b1f`) et `[data-theme=light]`, couleurs de séries (envoyés vert, échecs rouge, expirés ambre, file violet), grille de rangées, une colonne sous 700 px (FR-006), styles panneau/niveaux `ok`/`alert`/`off` (data-model.md `panel.Level`), bulle CSS d'infobulle (research R8)
- [ ] T008 `web/ui/layout.html` : `<html data-theme="dark">`, en-tête commun (titre, emplacement des sélecteurs, voyant `#live-status`, lien « Supervision » vers la section du README — FR-021), bandeau SIMULATION et badge masqué conservés ; accueil et 404 utilisent ce layout (FR-005)
- [ ] T009 Types `panel` et `row` dans `web.go` (data-model.md `panel.ID`, `panel.Title`, `panel.Value`, `panel.Delta`, `panel.Spark`, `panel.Help`, `panel.Level`, `panel.Note`, `row`) et gabarit partiel de panneau dans `web/ui/live.html` : titre, ⓘ focalisable (`tabindex="0"`, `aria-describedby`, `title`), valeur, écart (« — » si `Delta` nil), sparkline, note

**Checkpoint** : `go test ./...` vert ; la page actuelle s'affiche dans le nouveau layout sombre.

---

## Phase 3: User Story 1 — Voir d'un coup d'œil si tout va bien (P1) 🎯 MVP

**Goal** : rangées Envoi, File, Réception et Téléphone avec valeur, période, écart, courbe, infobulle et alerte.

**Independent Test** : `bsms demo`, `/dashboard` : chaque panneau a valeur, période, infobulle, courbe ; décomptes = `/metrics` et `bsms queue`.

### Tests (US1)

- [ ] T010 [P] [US1] Tests dans `web_test.go` : rangées et IDs dans l'ordre (data-model.md `row`, `panel.ID`), titres « Nom · P », textes d'infobulle mot pour mot (contracts/panels.md), `unknown` en `alert` dès 1 et `rejected` neutre (FR-009), `dlq` en alerte ≥ 1, « réception désactivée » en `off` (FR-011), « — » quand la période précédente précède l'historique
- [ ] T011 [P] [US1] Test de cohérence dans `metrics_test.go` : pour les 5 périodes, mêmes SMS fictifs finis : panneaux = `finished` du JSON ; différence des compteurs `/metrics` avant/après = nombres affichés ; en attente et DLQ = `bsms queue` = `/metrics` (SC-005)
- [ ] T012 [P] [US1] Test de courbe de la file dans `metrics_test.go` : SMS mis en file, envoyés, annulés et en DLQ à cheval sur les intervalles ; dernière valeur = `pending + sending` (data-model.md `bucket.Queued`, research R5)
- [ ] T013 [P] [US1] Test du panneau Téléphone dans `web_test.go` : phases `live.go` → libellés (contracts/panels.md `sender`), signal 0–5 → 0–4 barres, batterie sous `network.battery_low` en alerte, « inconnu » si `network` nil, opérateur jamais présent dans le HTML (FR-012, FR-002)

### Implementation (US1)

- [ ] T014 [US1] Reçus par intervalle : `receivedBuckets(from, step, n)` en une requête dans `inbox.go`, reporté dans data-model.md `bucket.Received` (0 si réception coupée)
- [ ] T015 [US1] Courbe de la file dans `metrics.go` : une requête bornée (research R5) remplissant data-model.md `bucket.Queued` ; T012 vert
- [ ] T016 [US1] Construire les rangées Envoi, File et événements (panneaux `queue`, `dlq` avec jauge), Réception dans `web.go` (`dashboardData` → `Rows`) avec `Help` de contracts/panels.md et niveaux ; T010, T011 verts
- [ ] T017 [US1] Rangée Téléphone dans `web.go` : `serviceState` + `s.network.health()` (nil accepté) + `networkConfig().BatteryLow`, sans lire l'opérateur (research R9) ; T013 vert
- [ ] T018 [US1] Gabarit `web/ui/live.html` : rangées titrées, panneaux via le partiel de T009, jauge file/DLQ en SVG, file (100 premiers + total) et 50 derniers événements dans le nouveau style (FR-020)
- [ ] T019 [US1] Test de confidentialité étendu dans `mask_test.go`/`web_test.go` : HTML, fragment et JSON sans numéro, alias, nom, texte, identifiant client, adresse BT ni opérateur sur données fictives connues (SC-006)

**Checkpoint** : MVP livrable — panneaux complets en 24 h et 7 j.

---

## Phase 4: User Story 2 — Suivre l'activité dans le temps (P1)

**Goal** : sélecteur 5 périodes dans l'URL, série temporelle en courbes superposées avec survol.

**Independent Test** : en démo, basculer les 5 périodes ; graphique, chiffres et URL suivent ; rechargement conservé.

- [ ] T020 [P] [US2] Tests dans `web_test.go` : liens du sélecteur (5 périodes, `refresh` conservé), `?period=xyz` → 24 h, série temporelle présente avec légende, `<title>` d'intervalle « 14:05 — envoyés 3, échecs 0, expirés 1 », message « aucune activité sur la période », JSON compatible avec les 5 périodes (FR-022, contracts/http.md)
- [ ] T021 [US2] Sélecteur de période dans `web/ui/dashboard.html` et `Periods` dans `web.go` (data-model.md `dashboardData`)
- [ ] T022 [US2] Série temporelle dans `web/ui/live.html` à partir de `charts.go` : 3 courbes + aires (opacité 0,15), axes, graduations, rectangles de survol focalisables, tableau `sr-only` conservé (FR-015, FR-016, research R8)
- [ ] T023 [US2] JSON du tableau de bord dans `web.go` : `period` = data-model.md `activity.Period` et `from` selon le type `period` (contracts/http.md) ; T020 vert

**Checkpoint** : US1 + US2 = tableau de bord statique complet.

---

## Phase 5: User Story 3 — Regarder vivre l'envoi en direct (P2)

**Goal** : direct par `/events/stream`, sélecteur de rafraîchissement, voyant, repli 30 s.

**Independent Test** : démo ouverte 1 min, changements en ≤ 3 s ; couper/relancer `serve`, voyant puis reprise seule.

- [ ] T024 [P] [US3] Tests dans `web_test.go` : `refresh` → `hx-trigger` et `data-refresh` selon le tableau de contracts/http.md, valeur inconnue → `live`, empreinte du fragment incluant `period` et `refresh` (204 inchangé)
- [ ] T025 [US3] Paramètre `refresh` et `Refreshes` (4 liens) dans `web.go` (data-model.md `dashboardData`) et sélecteur dans `web/ui/dashboard.html`
- [ ] T026 [US3] Direct dans `web/ui/app.js` : `EventSource` si `data-refresh=live`, debounce 300 ms → `htmx.trigger(document.body, "bsms:refresh")`, `onopen` → « direct » + rafraîchissement immédiat, `onerror` → « reconnexion », autres modes → « arrêté » (data-model.md « Transitions du direct », research R10)
- [ ] T027 [US3] Voyant sans JS dans `web/ui/layout.html` : « rafraîchi toutes les 30 s » par défaut, remplacé par `app.js` (FR-019)

**Checkpoint** : direct vérifié en démo (quickstart scénarios 4 à 6).

---

## Phase 6: User Story 4 — Santé de la machine bsms (P3)

**Goal** : rangée Stockage avec alerte de sauvegarde.

**Independent Test** : démo avec puis sans sauvegarde récente.

- [ ] T028 [P] [US4] Tests dans `web_test.go` : panneaux `db`, `backups`, `backup-age` (contracts/panels.md), « aucune sauvegarde » en alerte avec « lancer bsms backup », alerte au-delà de 48 h, pas d'alerte à 3 h
- [ ] T029 [US4] Rangée Stockage dans `web.go` depuis `storagePoints()` (research R9) et rendu dans `web/ui/live.html` ; T028 vert

---

## Phase 7: User Story 5 — Thème clair (P3)

**Goal** : bascule sombre/clair retenue par le navigateur, sur toutes les pages.

**Independent Test** : basculer, recharger : conservé ; vider les données du site : sombre.

- [ ] T030 [P] [US5] Créer `web/ui/theme.js` : lit `localStorage["bsms-theme"]`, pose `data-theme`, branche `#theme-toggle` (contracts/http.md « Thème ») ; vérifier qu'il est servi par `/ui/` (embed) dans `web_test.go`
- [ ] T031 [US5] Charger `/ui/theme.js` sans `defer` avant la feuille de style et ajouter le bouton `#theme-toggle` dans `web/ui/layout.html` ; test : accueil, tableau de bord et 404 portent `data-theme="dark"` et le bouton (FR-005)

---

## Phase 8: Polish

- [ ] T032 [P] Test de charge dans `metrics_test.go` (ignoré en `-short`) : 100 000 SMS sur 30 jours, `/dashboard` et `/dashboard/live` pour les 5 périodes en < 1 s (SC-004) ; sinon migration d'index `sms (queue, enqueued_at)` (research R5)
- [ ] T033 [P] Test CSP dans `web_test.go` : en-tête inchangé, aucun `style=`, `<script>` en ligne ni URL `http(s)://` externe dans les pages (SC-007)
- [ ] T034 [P] README.md « Accueil et tableau de bord » : rangées et périmètre des panneaux, périodes, direct et rafraîchissement, thème, changement de `from` en 7 j, lien Supervision (FR-023)
- [ ] T035 Captures sombre et claire en démo masquée pour le README (données fictives), puis dérouler quickstart.md (scénarios 1 à 11)
- [ ] T036 gofmt, `go vet ./...`, `go test ./...` ; commit `feat(dashboard): …` avec le trailer, PR, CI verte, squash-merge

---

## Dependencies & Execution Order

- Setup (T001) → Foundational (T002–T009) → US1 → US2 → US3 ; US4 et US5 dépendent seulement de Foundational.
- Dans Foundational : T002 → T003 → T004 ; T005 → T006 ; T007, T008 → T009.
- US2 réutilise les rangées de US1 (même gabarit `live.html`) : à faire après US1.
- US3 dépend de US2 (liens du sélecteur combinés `period` + `refresh`).
- Polish après les récits retenus.

## Parallel Opportunities

- Foundational : T005/T006 (charts) en parallèle de T002–T004 (metrics) et de T007 (CSS).
- US1 : T010, T011, T012, T013 (tests) ensemble ; puis T014 et T015 (fichiers différents).
- US4 (T028–T029) et US5 (T030–T031) en parallèle de US2/US3.
- Polish : T032, T033, T034 ensemble.

## Implementation Strategy

1. **MVP** : Setup + Foundational + US1 → panneaux lisibles (le besoin « SMS reçus 1 » incompris est résolu).
2. **+ US2** : périodes et série temporelle → tableau de bord complet, statique.
3. **+ US3** : direct.
4. **+ US4, US5** : stockage, thème clair.
5. Une seule PR à la fin (ou une par étape si elle devient trop grosse), README dans le même changement.
