# Implementation Plan: Mode démo `bsms demo`

**Branch**: `011-demo-mode` | **Date**: 2027-01-01 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `specs/011-demo-mode/spec.md`

## Summary

`bsms demo` lance `serve` sur une base de démo dédiée (`~/.config/bsms/demo/bsms.db`, marquée par
un réglage interne) avec un **téléphone simulé** à la place du téléphone D-Bus. Ce téléphone
implémente les interfaces existantes `phone`/`session` : la vraie passe (priorités, échéances,
reprises, DLQ, aucune relance d'un résultat inconnu) tourne donc telle quelle. Une base neuve
reçoit un carnet fictif complet (30 contacts dont 3 ayant refusé les SMS, 4 groupes) et 7 jours
d'historique ; un générateur soumet ensuite des SMS par le chemin de l'API. Les pages, `/health`,
le journal et la console signalent la simulation. `bsms demo --console` ouvre la console dans le
même processus, pages toujours servies ; `bsms console --demo` ouvre la base de démo ailleurs.

Garde-fou unique : sur une base de démo, `pass.run` refuse tout téléphone qui n'est pas simulé ;
la démo, elle, ne crée jamais le téléphone D-Bus et refuse toute base non marquée.

## Technical Context

**Language/Version**: Go 1.27 (module `github.com/adriens/bsms`)

**Primary Dependencies**: existantes (cobra, fang, bubbletea v2, lipgloss v2,
`modernc.org/sqlite`) ; `math/rand/v2` de la bibliothèque standard ; aucune nouvelle (R12)

**Storage**: SQLite, schéma inchangé ; base de démo distincte, marquée par le réglage `demo`
(R2) ; préparée sous `bsms.db.new` puis renommée

**Testing**: `go test` sur dossiers temporaires ; `simPhone` et générateur à graine fixe et délais
nuls ; horloge injectée ; `newPhone` qui échoue pour prouver qu'aucun D-Bus n'est ouvert ; serve
de démo sur port 0 (comme `serve_test.go`) ; console pilotée sans terminal (`newTestTUI`)

**Target Platform**: Linux (aucun Bluetooth requis pour la démo)

**Project Type**: CLI mono-binaire avec serveur HTTP local et console plein écran

**Performance Goals**: tableau de bord peuplé < 30 s après le lancement (SC-001) : création de la
base et de ~2 000 SMS d'historique en une transaction < 1 s ; ≥ 5 SMS/min au rythme normal
(SC-002) ; tous les états en 5 min (SC-003, première coupure planifiée à 2–3 min, R1)

**Constraints**: `CGO_ENABLED=0` ; écoute locale et authentification (principe I) ; aucun texte ni
contact dans le journal (principe II) ; aucune vraie base touchée (SC-005) ; messages en français

**Scale/Scope**: ~1 000 lignes de Go + tests ; README, aide de `demo` et `console`, constitution

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principe | Vérification | État |
|----------|--------------|------|
| I. Local et Bluetooth | la démo ouvre un port HTTP : **amendement MINOR requis** (1.3.0, R11), mêmes garanties que `serve` (lancement explicite, boucle locale seule, authentification) ; aucun Bluetooth, aucun service externe | ⚠️ → ✅ après amendement |
| II. Données protégées | base de démo 0600 dans un dossier 0700 ; données toutes fictives (+6870000xx, `example.nc`, `CRM-00xx`) ; journal sans texte ni contact, préfixé « démo · » | ✅ |
| III. Envoi sûr (NN) | aucun SMS réel possible : `simPhone` seul en démo, garde-fou dans `pass.run` sur une base de démo ; les règles d'envoi (refus des SMS, pas de relance d'un inconnu) s'appliquent au trafic simulé | ✅ |
| IV. Tests sans effet réel (NN) | téléphone simulé, dossiers temporaires, `newPhone` piégé ; aucun test ne touche `~/.config` | ✅ |
| V. CLI simple et stable | nouvelle commande `demo` et option `console --demo` ; codes 0/1/2 inchangés ; aucune dépendance | ✅ |
| VI. Envoi dès que possible | la démo traite la file en continu comme `serve` ; `send --queue --no-poll` sur base de démo reste permis | ✅ |
| Qualité | README et aides mis à jour avec le comportement ; pas de migration | ✅ |

Re-vérification post-design : ✅ sous réserve de l'amendement du principe I, commit dédié
approuvé par le mainteneur avant l'implémentation ([research.md](./research.md) R11).

## Project Structure

### Documentation (this feature)

```text
specs/011-demo-mode/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── cli.md
│   └── http.md
├── checklists/requirements.md
└── tasks.md             # /speckit-tasks
```

### Source Code (repository root)

```text
demo.go             # NOUVEAU : bsms demo (options, dossier, préparation/marquage/reset de la
                    # base, carnet fictif, historique), bsms console --demo (ouverture)
demo_phone.go       # NOUVEAU : simPhone/simSession (délais, résultats, coupures planifiées)
demo_traffic.go     # NOUVEAU : générateur (rythmes, tirages, textes fictifs) via apiRecipients
demo_test.go        # NOUVEAU : base marquée/refusée, reset, historique, carnet, garde-fous,
                    # simPhone, générateur, serve de démo, newPhone jamais appelé
serve.go            # a.serve(ctx, st, serveOptions) ; bannière et port occupé en démo ;
                    # générateur ; console à la place du journal (--console)
queue.go            # garde-fou errDemoStore au début de pass.run
store.go            # store.demo chargé à l'ouverture
api.go / web.go     # apiServer.simulation : /health "simulation", bandeau des pages
web/ui/layout.html, style.css  # bandeau SIMULATION, titre [démo]
logs.go, events.go  # préfixe « démo · » et "simulation": true en JSON
tui.go, tui_view.go # console --demo ; bandeau SIMULATION si st.demo ; simPhone sur base de démo
cli.go              # enregistrement de newDemoCmd ; aide racine
.specify/memory/constitution.md  # amendement 1.3.0 (commit dédié)
README.md           # section « Mode démo »
```

**Structure Decision**: package `main` à plat, comme le reste. Trois nouveaux fichiers pour la
démo (commande et base, téléphone, trafic) ; les fichiers existants ne gagnent que les points
d'accroche (options de serve, garde-fou, bandeaux).

## Complexity Tracking

| Violation | Why Needed | Simpler Alternative Rejected Because |
|-----------|------------|-------------------------------------|
| Principe I : second processus qui ouvre un port (`bsms demo`) | la démo doit servir l'accueil, le tableau de bord et l'API (FR-001) | `bsms serve --demo` : un drapeau sur la commande des vrais envois rend la confusion possible ; la commande distincte a été choisie à la spécification. Résolu par amendement MINOR, pas par exception. |
