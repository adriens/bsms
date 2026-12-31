# Research: Page d'accueil et tableau de bord web de `bsms serve`

Décisions techniques prises pour le plan. Aucune inconnue ne reste ouverte.

## R1 — htmx embarqué, sans module Go

- **Decision**: `htmx.org` 2.0.11 (licence 0BSD), fichier `htmx.min.js` copié dans `web/ui/`
  avec `LICENSE` et `VERSION`, servi par `bsms` sur `/ui/htmx.min.js`. Aucune extension htmx.
- **Rationale**: la demande nomme htmx ; ~50 Kio, aucune dépendance Go ajoutée (principe V) ;
  servi hors ligne (FR-014, SC-006), même méthode que Swagger UI (007 R10). Version et licence
  notées à côté du fichier (FR-015).
- **Alternatives considered**: Alpine.js ou un framework (plus lourd, non demandé) ; JavaScript
  écrit à la main (réécrit ce que fait htmx) ; CDN (interdit par FR-014).

## R2 — Rendu côté serveur avec `html/template`

- **Decision**: pages et fragments rendus par `html/template` (bibliothèque standard), gabarits
  dans `web/ui/*.html` embarqués par `go:embed`. Un seul gabarit par section (état, chiffres,
  file, histogramme, fil) sert à la fois la page complète et les mises à jour.
- **Rationale**: échappement HTML automatique (aucun texte injecté) ; page complète lisible sans
  JavaScript (FR-016) puisque le serveur rend tout ; htmx ne fait que remplacer des fragments.
- **Alternatives considered**: `templ` ou `gomponents` (dépendance Go de plus) ; JSON + rendu
  client (contraire à l'esprit htmx et au mode sans JavaScript).

## R3 — Mise à jour par sondage htmx toutes les 2 s, 204 si rien n'a changé

- **Decision**: la zone dynamique du tableau de bord porte
  `hx-get="/dashboard/live?period=24h&v=<empreinte>" hx-trigger="every 2s" hx-swap="outerHTML"`.
  Le serveur recalcule les sections, calcule l'empreinte (SHA-256 tronqué du HTML rendu) et
  répond **204** si elle est égale à `v` (htmx ne remplace rien sur 204), sinon le nouveau
  fragment, qui porte la nouvelle empreinte. L'accueil fait de même avec
  `/?part=status&v=…`.
- **Rationale**: 2 s ≤ 3 s exigées (FR-011, SC-003) ; aucune connexion longue (le
  `WriteTimeout` de 30 s de `serve` reste valable) ; le 204 évite de reconstruire le DOM, donc
  une bulle d'histogramme survolée ne disparaît pas ; plusieurs onglets marchent sans état côté
  serveur. Le coût d'un calcul (quelques requêtes indexées) est négligeable en local.
- **Alternatives considered**: SSE (extension htmx en plus, connexions ouvertes à gérer à
  l'arrêt, `WriteTimeout` à lever) ; WebSocket (dépendance) ; remplacer tout sans 204 (perte du
  survol, scintillement).

## R4 — Les chiffres viennent de la base, pas de compteurs en mémoire

- **Decision**: les mesures « SMS terminés » sont calculées sur la table `sms`
  (`finished_at`, `state`, `priority`), les mesures « en file » et « DLQ » sur les états
  actuels. Une seule requête par période lit `state, priority, finished_at` des SMS terminés
  dans `[début de la période précédente, maintenant)` ; le découpage par heure ou par jour et les
  totaux sont faits en Go, à l'heure locale de la machine.
- **Rationale**: mêmes chiffres que `bsms queue` et l'API (FR-018, SC-007), y compris pour les
  SMS envoyés par `send` hors de `serve` ; survit au redémarrage ; index `sms_finished`
  existant. 10 000 lignes se lisent en quelques millisecondes (SC-004).
- **Alternatives considered**: compteurs en mémoire alimentés par la passe (perdus au
  redémarrage, ignorent `send`) ; agrégation SQL par `strftime` (fuseau horaire délicat en
  SQLite, gain nul à cette échelle).

## R5 — Jeu de mesures nommé et documenté

- **Decision**: un fichier `metrics.go` décrit les mesures (nom, type, unité, description,
  attributs permis) dans une table Go unique, reprise par le tableau de bord, le résumé JSON et
  la documentation ([contracts/metrics.md](./contracts/metrics.md)). Noms au style des
  conventions OpenTelemetry (`bsms.sms.finished`, unité `{sms}`), attributs limités à
  `bsms.queue`, `bsms.sms.state`, `bsms.sms.priority`.
- **Rationale**: FR-017 : le futur export OTel publiera ces noms tels quels ; aucun attribut ne
  peut porter un numéro, un texte ou un identifiant client (FR-013).
- **Alternatives considered**: noms Prometheus (`bsms_sms_finished_total`) : l'export prévu est
  OTel, qui sait les convertir ; pas de `/metrics` (clarification Q1).

## R6 — Fil d'événements : tampon circulaire de 50, amorcé par la base

- **Decision**: `serve` garde en mémoire les 50 derniers événements (`event` existant, déjà
  sans numéro ni texte). Au démarrage, le tampon est amorcé avec les 50 SMS terminés les plus
  récents de la base (événements `sent`, `rejected`, `unknown`, `expired` datés de
  `finished_at`). Ensuite, chaque événement émis par la passe y est ajouté (en plus du
  journal). Le niveau affiché est celui du journal (`eventLevels`).
- **Rationale**: fil complet dès l'ouverture, même juste après un redémarrage (hypothèse de la
  spec) ; les événements sans trace en base (connexion impossible, téléphone de retour) ne
  vivent que pendant `serve`, ce qui est assumé.
- **Alternatives considered**: table d'événements en base (migration, volume, purge à gérer,
  non demandé) ; seulement la base (perd les événements de connexion).

## R7 — État du téléphone et de l'envoi

- **Decision**: `serve` branche `pass.status` sur un petit tracker (`liveStatus` le plus
  récent, protégé par un mutex). L'état affiché en découle : `sending` → actif, `pausing` → en
  pause entre deux envois, `waiting` → en attente de SMS, `retrying` → téléphone injoignable
  (prochain essai = `RetryAt`), `connecting` → connexion, `--no-poll` → désactivé.
- **Rationale**: réutilise ce que la ligne animée affiche déjà (pas de nouvel état à
  maintenir) ; `liveStatus` ne contient ni numéro ni texte (principe II).
- **Alternatives considered**: déduire l'état de la base (ne sait pas si le téléphone répond).

## R8 — Routes, authentification et 404

- **Decision**: nouvelles routes dans `apiRoutes` : `GET /{$}` (accueil, public),
  `GET /dashboard` (auth, HTML ou JSON selon `Accept`), `GET /dashboard/live` (auth, fragment
  ou 204), `GET /ui/` (fichiers statiques, public). Pas de route attrape-tout `/` (elle
  changerait les 405 en 404) : le mux est enveloppé ; quand aucune route ne correspond et
  que `Accept` contient `text/html`, son 404 devient une page HTML avec lien vers l'accueil,
  sinon la réponse actuelle est gardée. Authentification Basic existante : le navigateur affiche sa fenêtre et renvoie
  les identifiants aux requêtes htmx de la même origine.
- **Rationale**: un seul middleware d'auth, un seul contrôle `Host` (anti DNS rebinding,
  007 R3) ; `/ui/` et `/` publics ne révèlent rien de plus que `/health` (FR-002), comme
  `/docs` aujourd'hui.
- **Alternatives considered**: formulaire de connexion et cookie de session (gestion de
  session, CSRF : surface inutile pour un usage local à un utilisateur).

## R9 — Journal de `serve` : sondages non journalisés

- **Decision**: les réponses réussies (2xx) aux requêtes de sondage (`HX-Request: true` sur
  `/dashboard/live` et `/?part=status`) ne sont pas écrites dans le journal ; les erreurs
  (401, 5xx) le sont toujours.
- **Rationale**: un onglet ouvert produirait 30 lignes par minute et noierait les événements
  de la file.
- **Alternatives considered**: niveau debug (le journal n'en a pas ; ajout de `--log-level`
  hors périmètre) ; tout journaliser (illisible).

## R10 — Sécurité des pages

- **Decision**: en-têtes sur toutes les pages : `Content-Security-Policy: default-src 'self';
  img-src 'self' data:; style-src 'self'; script-src 'self'; frame-ancestors 'none'`,
  `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, `Cache-Control: no-store`
  pour les pages et fragments ; `/ui/` en cache public d'une heure. htmx configuré par
  `<meta name="htmx-config" content='{"includeIndicatorStyles":false}'>` (pas de style en
  ligne). Le petit comportement propre (bandeau « service injoignable », bascule de période)
  est dans `web/ui/app.js`, sans `eval`.
- **Rationale**: aucune ressource externe chargeable (SC-006 vérifiable) ; pas d'inclusion
  dans un cadre tiers ; aucun script en ligne.
- **Alternatives considered**: pas de CSP (rien n'empêcherait une régression vers un CDN).

## R11 — Apparence

- **Decision**: CSS écrit à la main (`web/ui/style.css`, ~250 lignes), polices système,
  variables de couleur reprises de bsms (violet `#6B50FF`, rose `#FF4FD8`, vert `#02BF87`),
  `prefers-color-scheme` pour clair/sombre, logo SVG (`web/ui/logo.svg`) en dégradé violet →
  rose comme `bsms about`. Histogramme en SVG rendu par le serveur, barres empilées
  (envoyés / échecs / expirés), valeurs exactes dans `<title>` (bulle au survol) et dans un
  tableau masqué pour les lecteurs d'écran.
- **Rationale**: aucune bibliothèque de graphiques ni de CSS ; marche sans JavaScript ;
  cohérent avec le terminal.
- **Alternatives considered**: Chart.js (dépendance JS, rendu client), Pico/Tailwind (CSS
  externe à embarquer).

## R12 — Période et conservation

- **Decision**: `period` = `24h` (24 barres horaires) ou `7d` (7 barres journalières), lu dans
  l'adresse (`/dashboard?period=7d`, `hx-push-url`). Valeur inconnue → `24h`. Si le début de la
  période précédente est plus ancien que la durée de conservation (réglage `retention`), la
  page affiche « données antérieures au <date> non conservées » et l'écart n'est pas calculé.
- **Rationale**: lien partageable et rechargement (US4) ; un écart faussé par la purge serait
  trompeur.
- **Alternatives considered**: écart calculé quand même (faux pour `retention` < 14 jours).
