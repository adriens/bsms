# Tasks: Page d'accueil et tableau de bord web de `bsms serve`

**Input**: Design documents from `specs/010-web-dashboard/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/http.md, contracts/metrics.md, quickstart.md

**Tests**: demandés (principe IV, scénarios de test indépendants de la spec, SC-005/SC-007
vérifiés automatiquement) ; `httptest`, bases temporaires, horloge `st.now` injectée,
`fakePhone`, numéros fictifs (+687000001…), jamais de vrai téléphone.

## Format: `[ID] [P?] [Story] Description`

## Phase 1: Setup

- [X] T001 Vérifier la base de départ : `task lint test` au vert sur la branche `010-web-dashboard`
- [X] T002 [P] Copier `htmx.min.js` 2.0.11 (npm `htmx.org`) et sa licence 0BSD dans web/ui/htmx.min.js et web/ui/htmx-LICENSE, écrire web/ui/VERSION (« htmx.org 2.0.11 (https://www.npmjs.com/package/htmx.org), 0BSD ») (research.md R1, FR-015)
- [X] T003 [P] Créer web/ui/style.css (variables violet `#6B50FF`, rose `#FF4FD8`, vert `#02BF87`, polices système, `prefers-color-scheme`, cartes, tableau, bandeau, barres SVG par classes, aucun style en ligne), web/ui/logo.svg (mot « bsms » en dégradé violet → rose) et web/ui/favicon.svg (research.md R11)
- [X] T004 Ajouter `go:embed web/ui` et `uiFS` (sous-dossier `web/ui`) dans assets.go, et `uiTemplates` (`html/template` parsé depuis `web/ui/*.html`) dans web.go

---

## Phase 2: Foundational (bloquant)

- [X] T005 Créer web.go : `securityHeaders(w)` (CSP `default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; frame-ancestors 'none'`, `nosniff`, `Referrer-Policy: no-referrer`, `Cache-Control: no-store`) et `renderPage(w, name, data)` (research.md R10)
- [X] T006 Créer web/ui/layout.html : gabarit commun (`<meta name="htmx-config" content='{"includeIndicatorStyles":false}'>`, style.css, favicon, htmx.min.js et app.js en `defer`, en-tête avec logo, bandeau « service injoignable » caché, pied avec version et lien vers le dépôt)
- [X] T007 Créer web/ui/app.js (~40 lignes, sans `eval`) : affiche le bandeau sur `htmx:sendError`, le cache sur `htmx:afterRequest` réussi (research.md R10, edge case « serve arrêté »)
- [X] T008 Ajouter la route `GET /ui/` (public, `http.FileServerFS(uiFS)`, `Cache-Control: public, max-age=3600`, fichier inconnu → 404) à `apiRoutes` dans api.go (contracts/http.md `GET /ui/{fichier}`)
- [X] T009 Ajouter `fingerprint(html []byte) string` (SHA-256 tronqué à 16 hex) et `serveFragment(w, r, name, data)` qui rend dans un tampon, compare à `?v=` et répond 204 sans corps si égal, dans web.go (research.md R3)
- [X] T010 Dans `logged()` de api.go, ne pas journaliser les réponses 2xx aux requêtes `HX-Request: true` sur `/?part=status` et `/dashboard/live` (research.md R9, contracts/http.md « Journal »)
- [X] T011 [P] Tests fondation dans web_test.go : en-têtes de sécurité, `/ui/htmx.min.js` et `/ui/style.css` servis sans auth avec cache, `/ui/absent` → 404, `serveFragment` → 204 sur empreinte égale et 200 sinon, sondage réussi absent du journal mais 401 journalisé

**Checkpoint** : socle web prêt.

---

## Phase 3: User Story 1 - Ouvrir l'adresse de `serve` et savoir où l'on est (Priority: P1) 🎯 MVP

**Goal**: `/` affiche une page d'accueil publique ; une adresse inconnue donne une 404 avec lien de retour.

**Independent Test**: lancer `serve`, ouvrir `/` sans identifiants : version, état, SMS en attente et liens qui aboutissent tous.

### Tests

- [X] T012 [P] [US1] Tests dans web_test.go : `GET /` sans auth → 200 HTML avec version, « envoi actif » ou « envoi désactivé » (`--no-poll`), nombre en attente, liens `/docs/`, `/openapi.json`, `/health`, `/dashboard`, dépôt ; chaque lien local répond < 400 ; `/?part=status` → fragment puis 204 avec la même empreinte ; après mise en file le fragment change ; `/nimporte` → 404, HTML avec `href="/"` si `Accept: text/html`, JSON sinon ; `Host` étranger → 421

### Implementation

- [X] T013 [US1] Créer `homeData` depuis `serviceState` (data-model.md `serviceState.Version`, `serviceState.Poll`, `serviceState.Pending` ; rien d'autre, FR-002) et le handler `home` (`/` complet, `?part=status` fragment via `serveFragment`) dans web.go
- [X] T014 [P] [US1] Créer web/ui/index.html (logo, version, zone d'état `hx-get="/?part=status&v=…" hx-trigger="every 2s" hx-swap="outerHTML"`, cartes de liens) et web/ui/notfound.html (message, lien vers `/`)
- [X] T015 [US1] Enregistrer `GET /{$}` (public) dans `apiRoutes` de api.go et envelopper le mux par `htmlNotFound` (web.go) : 404 HTML si aucune route ne correspond et `Accept` contient `text/html`, sinon réponse actuelle, 405 inchangés (research.md R8)

**Checkpoint** : plus de 404 sur `/` (SC-001).

---

## Phase 4: User Story 2 - Suivre l'activité d'un coup d'œil (Priority: P1)

**Goal**: `/dashboard` authentifié montre l'état de l'envoi et six chiffres clés avec écart, mis à jour seuls ; résumé JSON.

**Independent Test**: base de test avec des SMS dans chaque état ; chaque chiffre est le décompte attendu ; un envoi simulé change les chiffres au sondage suivant.

### Tests

- [X] T016 [P] [US2] Tests dans metrics_test.go : table des mesures valide (noms `bsms.` uniques, attributs parmi les trois permis, contracts/metrics.md) ; `activity` 24h avec 12 envoyés dans la période et 8 dans la précédente → `Finished.sent=12`, `Delta.sent=4` ; SMS à la limite de période ; `cancelled` ignoré ; `Pending`, `Sending`, `DLQ` égaux à `stateCounts`/`dlqTotals` (SC-007) ; `retention` de 1 jour → `Previous` et `Delta` absents
- [X] T017 [P] [US2] Tests dans events_test.go : le tracker garde le dernier `liveStatus` ; libellés de data-model.md `serviceState` pour chaque phase, `retrying` avec délai, `Poll=false` → « envoi désactivé »
- [X] T018 [P] [US2] Tests dans web_test.go : `/dashboard` sans auth → 401 + `WWW-Authenticate` ; avec auth → HTML avec les six cartes et l'état ; `Accept: application/json` → résumé conforme à contracts/http.md (clés, `delta` null hors conservation, `Vary: Accept`) ; `/dashboard/live` → fragment puis 204 ; aucune réponse ne contient de numéro, alias, nom, texte ni `message_id` des données de test (SC-005)

### Implementation

- [X] T019 [P] [US2] Créer metrics.go : type `metric` (data-model.md `metric.Name`, `metric.Kind`, `metric.Unit`, `metric.Description`, `metric.Attributes`) et la table des quatre mesures de contracts/metrics.md ; type `metricPoint` (data-model.md `metricPoint.Metric`, `metricPoint.Attributes`, `metricPoint.Value`)
- [X] T020 [US2] Ajouter `store.finishedSince(from time.Time)` (state, priority, finished_at des SMS terminés de la file, index `sms_finished`) dans store.go
- [X] T021 [US2] Implémenter `store.activity(period, now)` (data-model.md `activity.Period`, `activity.From`, `activity.To`, `activity.Finished`, `activity.Previous`, `activity.Delta`, `activity.Pending`, `activity.Sending`, `activity.DLQ`, `activity.RetainedSince`) et `parsePeriod` (valeur inconnue → `24h`) dans metrics.go (research.md R4, R12)
- [X] T022 [P] [US2] Créer events.go : `statusTracker` (mutex, dernier `liveStatus`) et `serviceState(poll, now)` (data-model.md `serviceState.Phase`, `serviceState.RetryAt` et libellés) (research.md R7)
- [X] T023 [US2] Dans serve.go, créer le tracker, le brancher sur `ps.status`, et le passer à `apiServer` (nouveau champ) avec `poll`
- [X] T024 [US2] Handler `dashboard` dans web.go : négociation `Accept` (JSON si premier type `application/json`), `Vary: Accept`, résumé JSON de contracts/http.md, sinon page ; handler `dashboardLive` (fragment via `serveFragment`) ; routes `GET /dashboard` et `GET /dashboard/live` (auth) dans `apiRoutes` de api.go
- [X] T025 [P] [US2] Créer web/ui/dashboard.html (page, sélecteur de période, zone `live`) et web/ui/live.html (état de l'envoi, six cartes avec valeur et écart ▲/▼, avertissement de conservation, zone portant `hx-get="/dashboard/live?period=…&v=…" hx-trigger="every 2s" hx-swap="outerHTML"`)

**Checkpoint** : US1 et US2 livrables ensemble (MVP P1).

---

## Phase 5: User Story 3 - Voir la file et l'activité récente (Priority: P2)

**Goal**: file dans l'ordre d'envoi, histogramme horaire, fil des 50 derniers événements en direct.

**Independent Test**: base de test ; ordre de la file, barres de l'histogramme, nouvel événement dans le fil après un envoi simulé.

### Tests

- [X] T026 [P] [US3] Tests dans metrics_test.go : `Buckets` 24h → 24 tranches à l'heure locale (fuseau `Pacific/Noumea` forcé dans le test), `Failed` = rejected + unknown, base vide → tranches à zéro
- [X] T027 [P] [US3] Tests dans events_test.go : `eventRing` garde les 50 derniers, le plus récent en tête ; amorçage depuis la base (état, `finished_at`, cause sauf pour `sent`) ; ajout concurrent sûr (`-race`)
- [X] T028 [P] [US3] Tests dans web_test.go : file low, urgent, high → ordre urgent, high, low avec rangs 1, 2, 3 ; 120 SMS actifs → 100 lignes et « 120 au total » ; histogramme avec `<title>` aux valeurs exactes ; un événement `rejected` ajouté apparaît en tête avec le niveau avertissement ; file vide → « file vide », période sans activité → « aucune activité sur la période »

### Implementation

- [X] T029 [US3] Calculer `activity.Buckets` (data-model.md `activity.Buckets`, `bucket.Start`, `bucket.Sent`, `bucket.Failed`, `bucket.Expired`) dans `store.activity` de metrics.go
- [X] T030 [P] [US3] Ajouter `eventRing` (data-model.md `eventRing.items`, `eventRing.mu`) avec `add(event)` et `latest()` dans events.go, et `store.recentFinished(50)` dans store.go (research.md R6)
- [X] T031 [US3] Dans serve.go, amorcer le tampon au démarrage et envelopper `ps.log` pour ajouter chaque `event` au tampon en plus du journal
- [X] T032 [US3] Construire `queueRow` (data-model.md `queueRow.Rank`, `queueRow.ID`, `queueRow.Priority`, `queueRow.State`, `queueRow.Age`, `queueRow.Deadline`) depuis `queueView(viewQueue, "", 0)`, limité à 100 + total, et le niveau de chaque événement depuis `eventLevels`, dans web.go
- [X] T033 [US3] Rendre l'histogramme en SVG côté serveur (barres empilées par classes CSS, `<title>` par barre, tableau masqué pour lecteurs d'écran) et ajouter file et fil à web/ui/live.html (research.md R11)

**Checkpoint** : tableau de bord complet en vue 24 h.

---

## Phase 6: User Story 4 - Changer de période (Priority: P3)

**Goal**: basculer chiffres et histogramme entre 24 heures et 7 jours, choix gardé dans l'adresse.

**Independent Test**: choisir « 7 jours » : 7 barres journalières, comparaison avec les 7 jours précédents, adresse `/dashboard?period=7d`.

- [X] T034 [P] [US4] Tests dans metrics_test.go et web_test.go : `7d` → 7 tranches journalières locales et écart sur les 7 jours précédents ; `/dashboard?period=7d` rend la vue 7 jours ; `period=abc` → 24h ; le fragment porte `period=7d`
- [X] T035 [US4] Sélecteur « 24 heures / 7 jours » en liens `<a href="/dashboard?period=…">` avec `hx-get`, `hx-target`, `hx-push-url="true"` (marche aussi sans JS) dans web/ui/dashboard.html, et tranches journalières dans `store.activity` de metrics.go

---

## Phase 7: Polish & Cross-Cutting

- [X] T036 [P] Test de performance dans metrics_test.go : 10 000 SMS terminés → `activity` + rendu complet < 1 s (SC-004)
- [X] T037 [P] Test hors ligne dans web_test.go : aucune réponse HTML ne contient `http://` ou `https://` hors du lien vers le dépôt, aucun attribut `style=` ni `<script>` en ligne (SC-006, R10)
- [X] T038 Mettre à jour README.md : section « Accueil et tableau de bord » (adresse, identifiants `bsms config get api.user|api.password`, contenu, résumé JSON avec exemple curl, sans JavaScript, thème) et tableau des mesures de contracts/metrics.md (FR-019) ; mentionner htmx dans les composants tiers
- [X] T039 Valider : `task lint test build`, puis quickstart.md (navigateur, sans JS, thème, arrêt/reprise de `serve`) avec `--no-poll` et base temporaire, sans envoi réel

---

## Dependencies & Execution Order

- Phase 1 → Phase 2 → US1 (Phase 3) → US2 (Phase 4) → US3 (Phase 5) → US4 (Phase 6) → Polish.
- US1 ne dépend que de la fondation. US2 dépend de la fondation (routes, fragments) ; le
  tracker (T022–T023) sert aussi l'état de l'accueil, qui affiche d'abord `Poll` et `Pending`.
- US3 enrichit les gabarits et `activity` d'US2. US4 étend `activity` (tranches journalières)
  et le sélecteur de dashboard.html.
- Dans chaque phase : tests d'abord (doivent échouer), puis implémentation.

## Parallel Examples

- Phase 1 : T002 et T003 (fichiers distincts).
- US2 : T016, T017, T018 ensemble ; puis T019, T022, T025 ensemble ; puis T020 → T021 → T024.
- US3 : T026, T027, T028 ensemble ; T030 en parallèle de T029.

## Implementation Strategy

- **MVP** : Phases 1–4 (US1 + US2, toutes deux P1) : plus de 404, tableau de bord avec état et
  chiffres. Livrable seul.
- Puis US3 (file, histogramme, fil), puis US4 (période), puis Polish et README.
- Une PR, commits sémantiques par phase ; `task lint test` au vert à chaque checkpoint.
