# Quickstart : valider le tableau de bord

## Prérequis

```bash
export GOTMPDIR=~/.cache/gotmp
go build -o bin/bsms . && bin/bsms demo --reset   # http://127.0.0.1:8090/dashboard, demo / demo
```

## Tests automatiques

```bash
gofmt -l . && go vet ./... && go test ./...
go test -run 'Dashboard|Chart|Period|Panel' -count=1 .
```

Ils couvrent : périodes et intervalles alignés (R4, fuseau à 30 min), courbe de la file (R5),
décomptes = JSON = `/metrics` pour les 6 périodes (SC-005), absence de données personnelles
dans HTML, fragment et JSON (SC-006), CSP et absence d'origine externe (SC-007), compatibilité
du JSON (FR-022), `refresh` → `hx-trigger` ([contracts/http.md](contracts/http.md)).

## Scénarios manuels (démo)

| # | Action | Attendu |
|---|---|---|
| 1 | Ouvrir `/dashboard` | Thème sombre, 6 rangées, titres « … · 24 h », ⓘ sur chaque panneau (SC-001, SC-002) |
| 2 | Cliquer 15 min, 1 h, 6 h, 7 j ; recharger | Courbes, chiffres et graduations changent ; l'URL garde `period` |
| 3 | Survoler / tabuler sur un intervalle | Heure de début et valeurs exactes |
| 4 | Laisser ouvert en « direct » 1 min | Événements et file bougent en ≤ 3 s (SC-003) |
| 5 | Arrêter puis relancer `bsms demo` | Voyant « reconnexion » puis « direct », page à jour en ≤ 30 s |
| 6 | Choisir « arrêt » | Page figée |
| 7 | Basculer en clair, recharger ; vider les données du site | Clair conservé, puis retour au sombre |
| 8 | Fenêtre 360 px | Une colonne, pas de défilement horizontal (SC-008) |
| 9 | JS désactivé | Page lisible, valeurs en `<title>` et tableau, « rafraîchi toutes les 30 s » |
| 10 | Réseau coupé (hors ligne) | Tout s'affiche ; onglet Réseau : aucune autre origine (SC-007) |
| 11 | `/` et une URL inconnue | Accueil et 404 au nouveau thème, contenu inchangé |

## Performance (SC-004)

Test de charge : base temporaire de 100 000 SMS répartis sur 30 jours, `GET /dashboard` et
`/dashboard/live` pour chaque période en moins de 1 s, agrégats lus dans les vues `agg_*`
indexées (research R12) ; `EXPLAIN QUERY PLAN` sans `SCAN sms` ni `SCAN inbox`.

## Captures

`bsms demo --mask`, capture headless de `/dashboard` en sombre et en clair pour le README
(données fictives uniquement).
