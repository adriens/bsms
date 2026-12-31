# Implementation Plan: Page d'accueil et tableau de bord web de `bsms serve`

**Branch**: `010-web-dashboard` | **Date**: 2026-12-31 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `specs/010-web-dashboard/spec.md`

## Summary

`bsms serve` sert une page d'accueil publique sur `/` (logo, version, état, SMS en attente,
liens) et un tableau de bord protégé par les identifiants de l'API sur `/dashboard` : état du
téléphone et de l'envoi, six chiffres clés avec écart sur 24 h ou 7 jours, file dans l'ordre
d'envoi, histogramme horaire ou journalier, fil des 50 derniers événements. Les pages sont
rendues côté serveur (`html/template`) et lisibles sans JavaScript ; htmx, embarqué, les met
à jour en sondant un fragment toutes les 2 s, avec une réponse 204 quand rien n'a changé.

Les chiffres sont calculés sur la table `sms` (mêmes décomptes que `bsms queue`) à travers un
jeu de mesures nommé au style OpenTelemetry (`bsms.sms.finished`, `bsms.sms.queued`…), déclaré
une seule fois dans `metrics.go` et repris par le futur export. Le fil d'événements est un
tampon de 50 en mémoire, amorcé par la base et alimenté par la passe. `/dashboard` répond aussi
en JSON (Q1 → A) ; les pages sont toujours servies (Q2 → A).

Aucune dépendance Go ajoutée. Une ressource tierce embarquée : htmx 2.0.11 (0BSD).

## Technical Context

**Language/Version**: Go 1.27 (module `github.com/adriens/bsms`)

**Primary Dependencies**: existantes ; bibliothèque standard (`net/http`, `html/template`,
`embed`, `crypto/sha256`) ; htmx 2.0.11 embarqué comme fichier statique, pas comme module Go
(R1)

**Storage**: SQLite existant, sans migration ; lecture de `sms` (index `sms_finished` et
`sms_order`) ; tampon d'événements en mémoire (R6)

**Testing**: `go test` ; `httptest` sur le handler de l'API ; bases temporaires avec SMS datés
(horloge `st.now` injectée) ; `fakePhone` ; recherche de numéros et textes fictifs dans toutes
les réponses ; contrôle des en-têtes CSP ; vérification manuelle navigateur (quickstart)

**Target Platform**: Linux, navigateurs récents (Firefox, Chromium) sur la même machine

**Project Type**: CLI mono-binaire avec un mode démon et une interface web locale

**Performance Goals**: page complète < 1 s avec 10 000 SMS (SC-004) ; changement visible
≤ 3 s (sondage 2 s, FR-011) ; fragment inchangé → 204 sans corps

**Constraints**: hors ligne, aucune requête externe (CSP `'self'`) ; aucun numéro, alias, nom,
texte ni identifiant client dans les réponses (FR-013) ; lecture seule ; `CGO_ENABLED=0` ;
textes en français

**Scale/Scope**: ~700 lignes de Go + tests, 4 gabarits HTML, ~250 lignes de CSS, ~40 lignes de
JS propre, htmx (~50 Kio), README

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principe | Vérification | État |
|----------|--------------|------|
| I. Local et Bluetooth | aucun nouveau port : routes ajoutées au serveur de `serve` (boucle locale, contrôle `Host`) ; tableau de bord authentifié ; accueil et `/ui/` publics comme `/health` et `/docs`, sans rien révéler de plus que `/health` (R8) ; aucune requête sortante, CSP `'self'` (R10) ; pas de télémétrie : les mesures sont calculées et affichées localement, l'export OTel reste hors périmètre | ✅ |
| II. Données protégées | réponses limitées au numéro interne `#id`, priorité, état, heures, causes produites par bsms ; `event` et `liveStatus` déjà sans numéro ni texte ; attributs de mesures fermés ; test automatique sur toutes les réponses (SC-005) ; journal inchangé, sondages réussis non journalisés (R9) | ✅ |
| III. Envoi sûr (NN) | lecture seule (FR-012) : aucune action d'envoi, d'annulation ni de relance ; « envoyé » = accepté par le téléphone (libellé repris du CLI) | ✅ |
| IV. Tests sans effet réel (NN) | `httptest`, bases temporaires, `fakePhone`, aucun envoi | ✅ |
| V. CLI simple et stable | aucune commande ni option ajoutée (Q2 → A) ; codes de sortie inchangés ; aucune dépendance Go ; htmx justifié (R1) avec licence et version | ✅ |
| VI. Envoi dès que possible | la passe de `serve` est inchangée ; le tableau de bord ne fait qu'observer | ✅ |
| Qualité | `gofmt`, `go vet`, `go test` ; pas de migration ; README dans le même changement | ✅ |

Re-vérification post-design : ✅ inchangé ([data-model.md](./data-model.md),
[contracts/http.md](./contracts/http.md), [contracts/metrics.md](./contracts/metrics.md)).

## Project Structure

### Documentation (this feature)

```text
specs/010-web-dashboard/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── http.md          # routes /, /dashboard, /dashboard/live, /ui/, 404, résumé JSON
│   └── metrics.md       # noms, unités, attributs ; correspondance avec les cartes
├── checklists/requirements.md
└── tasks.md             # /speckit-tasks
```

### Source Code (repository root)

```text
web.go            # handlers /, /dashboard, /dashboard/live, /ui/, 404 ; négociation HTML/JSON ;
                  # empreinte et 204 ; en-têtes de sécurité ; rendu des gabarits
web_test.go       # contrat HTTP, 204, confidentialité, CSP, page complète sans JS, 404
metrics.go        # table des mesures, activity() : périodes, écart, histogramme, conservation
metrics_test.go   # décomptes par période et heure locale, écart, égalité avec bsms queue
events.go         # eventRing (50), amorçage depuis la base, tracker de liveStatus
events_test.go
web/ui/           # index.html, dashboard.html, live.html, notfound.html, style.css, app.js,
                  # logo.svg, favicon.svg, htmx.min.js, htmx-LICENSE, VERSION
assets.go         # go:embed web/ui
api.go            # routes ajoutées à apiRoutes ; logged() saute les sondages réussis
serve.go          # branche pass.status et pass.log vers le tracker et le tampon
store.go          # finishedSince(from) : state, priority, finished_at ; recentFinished(50)
README.md         # accueil, tableau de bord, accès, liste des mesures
```

**Structure Decision**: la couche web est isolée dans `web.go`, `metrics.go` et `events.go` ;
elle réutilise le serveur, l'authentification et le contrôle `Host` de `api.go`, et ne lit la
base qu'en lecture. `openapi.json` reste centré sur l'API SMS ; le résumé JSON de
`/dashboard` est documenté dans le README et [contracts/http.md](./contracts/http.md).

## Complexity Tracking

| Écart | Pourquoi | Alternative plus simple rejetée |
|-------|----------|---------------------------------|
| htmx (~50 Kio JS) embarqué | demandé ; mises à jour sans recharger, sans écrire de JS (R1) | JS écrit à la main : réécrit htmx ; rechargement de page : contraire à FR-011 |
| tampon d'événements en mémoire | événements de connexion absents de la base (R6) | table d'événements : migration et purge pour un fil de 50 lignes |
