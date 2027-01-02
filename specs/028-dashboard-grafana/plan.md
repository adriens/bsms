# Implementation Plan: Tableau de bord façon Grafana

**Branch**: `028-dashboard-grafana` | **Date**: 2027-01-02 | **Spec**: [spec.md](./spec.md)

## Summary

Refondre `/dashboard` en grille de panneaux sombre « façon Grafana », sans Grafana ni
bibliothèque de graphiques : rangées titrées, panneaux avec période, infobulle de périmètre,
écart et courbe miniature, série temporelle en courbes superposées sur six périodes
(15 min à 7 jours), courbe de la file reconstituée depuis l'historique, rangées Téléphone et
Stockage, thème sombre par défaut avec bascule retenue, et direct par `/events/stream`.
Tout l'historique affiché (envois finis, reçus, période précédente, courbe de la file) est lu
dans les **vues de reporting**, comme Rill, DuckDB et la skill : agrégats par les vues à la
minute `agg_message_minute` et `agg_queue_minute`, détail non agrégé par `fact_message` ; une
seule définition des indicateurs (research R11, R12).

Approche : on garde l'architecture de la 010 (gabarits Go, SVG calculé côté serveur, zone
rafraîchie par htmx avec empreinte et 204). Le direct ne pousse pas de HTML : `app.js` écoute
le flux SSE existant et demande à htmx de recharger la zone (debounce 300 ms). En direct, la
zone se recharge aussi chaque seconde, flux ou pas. Aucune nouvelle dépendance ; la migration 13 étend
`fact_message` (`enqueued_utc`, `finished_utc`), ajoute les deux vues d'agrégats et leurs index
sur expression.

## Technical Context

**Language/Version**: Go 1.27 (`CGO_ENABLED=0`), paquet `main` unique à la racine.

**Primary Dependencies**: bibliothèque standard (`html/template`, `net/http`), `modernc.org/sqlite`
(déjà là). Côté navigateur : htmx déjà embarqué (`web/ui/htmx.min.js`), `EventSource` natif.
Aucune dépendance ajoutée.

**Storage**: SQLite existant, lu par les vues de reporting. Agrégats : `agg_message_minute`
(envois finis, reçus) et `agg_queue_minute` (entrées et sorties de file). Détail non agrégé :
`fact_message`. Migration 13 : `fact_message` recréée avec `enqueued_utc` et `finished_utc`,
deux vues `agg_*`, index sur les expressions de minute (R11, R12). L'état courant en direct
(file en cours, journal récent, téléphone) garde ses lectures partagées avec la CLI et l'API.

**Testing**: `go test ./...` avec `httptest`, base temporaire et horloge fixée (`st.now`),
comme `web_test.go` et `metrics_test.go`. Capture headless en démo pour la vérification visuelle.

**Target Platform**: Linux ; navigateurs récents (Firefox, Chromium) sur la boucle locale.

**Project Type**: CLI avec API et pages web locales (`bsms serve`, `bsms demo`).

**Performance Goals**: page et zone en moins de 1 s avec 100 000 SMS (SC-004) ; direct en 3 s
au plus (SC-003).

**Constraints**: CSP stricte des pages (`default-src 'self'`, pas de script ni de style en
ligne) ; aucune autre origine ; aucune donnée personnelle (FR-002) ; page lisible sans JS.

**Scale/Scope**: un utilisateur, quelques onglets ; 6 rangées, ~14 panneaux, 1 série temporelle.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principe | Vérification | Statut |
|---|---|---|
| I. Local et Bluetooth | Tout est servi par `serve`/`demo` sur la boucle locale, derrière l'authentification ; ni CDN, ni police distante, ni télémétrie (CSP `'self'`, SC-007). | ✅ |
| II. Données personnelles | Historique lu dans les vues, sans texte ni clé ; panneaux agrégés et n° interne `#12` seulement ; ni numéro, alias, texte, opérateur, adresse BT (FR-002, test SC-006). L'opérateur de `/health` n'est pas repris. | ✅ |
| III. Envoi sûr | Page en lecture seule ; « envoyés » = acceptés par le téléphone ; « résultat inconnu » en alerte invite à vérifier, sans action de relance. | ✅ |
| IV. Tests sans effet réel | Tests sur base temporaire, horloge figée, `fakePhone`/démo ; aucun Bluetooth. | ✅ |
| V. CLI simple et stable | Aucune commande ni code de sortie modifiés ; JSON du tableau de bord compatible (FR-022) ; aucune dépendance. | ✅ |
| VI. Envoi dès que possible | Non concerné (affichage seul). | ✅ |
| Qualité | gofmt, vet, tests ; README mis à jour dans le même changement (FR-023). | ✅ |

Re-vérification après la phase 1 : inchangée, aucun écart (pas de Complexity Tracking).

## Project Structure

### Documentation (this feature)

```text
specs/028-dashboard-grafana/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── http.md        # /dashboard, /dashboard/live, JSON, paramètres
│   └── panels.md      # chaque panneau : titre, valeur, infobulle, alerte
└── tasks.md           # /speckit-tasks
```

### Source Code (repository root)

```text
report.go         # migration 13 : fact_message + enqueued_utc, finished_utc ; agg_message_minute, agg_queue_minute ; index
metrics.go        # périodes (5), intervalles, activity() sur agg_message_minute et agg_queue_minute
web.go            # dashboardData → rangées et panneaux, SVG (sparkline, courbes, jauge)
charts.go         # NOUVEAU : géométrie SVG pure (polyline, aire, axes, graduations)
network.go        # lecture de l'état réseau pour le panneau Téléphone (sans opérateur)
api.go            # routes inchangées ; paramètre refresh
web/ui/
├── layout.html   # bascule de thème, data-theme, voyant du direct, lien Supervision
├── dashboard.html# en-tête : sélecteurs période et rafraîchissement
├── live.html     # rangées et panneaux
├── style.css     # thème sombre par défaut + clair, grille, panneaux, infobulles CSS
├── theme.js      # NOUVEAU, chargé sans defer : applique le thème retenu avant l'affichage
└── app.js        # direct : EventSource → htmx.trigger ; voyant ; repli
web_test.go, metrics_test.go, report_test.go, charts_test.go (NOUVEAU), demo_test.go, mask_test.go
README.md         # section « Accueil et tableau de bord »
```

**Structure Decision**: on reste dans le paquet `main` à la racine (réorganisation reportée,
#149). Seul `charts.go` est ajouté, pour isoler la géométrie SVG testable sans HTTP.

## Complexity Tracking

Aucun écart à justifier.
