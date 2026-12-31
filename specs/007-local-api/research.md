# Research: API locale d'envoi de SMS (`bsms serve`)

## R1 — Écoute HTTP

- **Decision**: `net/http` ; deux écouteurs `127.0.0.1:PORT` et `[::1]:PORT` (port 8080 par
  défaut, `--port`). Si `::1` est indisponible (IPv6 désactivé), avertissement et IPv4 seul ;
  si `127.0.0.1` échoue (port occupé), `serve` sort en erreur (code 1) en citant `--port`.
  Aucune option d'adresse (Q1 → A). `--port 0` choisit un port libre (tests) et l'affiche.
- **Rationale**: boucle locale stricte (principe I), routage par motifs de Go 1.22+.
- **Alternatives**: socket Unix (écarté par l'utilisateur), `0.0.0.0` (interdit).

## R2 — Compatibilité « SMS Gateway for Android »

Source : OpenAPI officiel 1.81 (capcom6.github.io/android-sms-gateway/swagger.json), client Go
`android-sms-gateway/client-go` (chemins `/messages`, URL de base configurable).

- **Decision**: routes `POST /messages`, `GET /messages`, `GET /messages/{id}`,
  `DELETE /messages/{id}`, `GET /health` ; alias `/message` et `/message/{id}` (exemple curl du
  serveur local Android). Corps : `textMessage.text` (ou `message`, déprécié), `phoneNumbers`
  (1 à 100, uniques), `id` (≤ 36), `priority` (entier −128..127), `ttl` (secondes) ou
  `validUntil` (RFC 3339, exclusif avec `ttl`). Réponse 202 `GetMessageResponse` : `id`,
  `deviceId`, `state`, `recipients[]{phoneNumber,state,error}`, `isHashed`, `isEncrypted`,
  `states`, plus l'extension `bsms`. Erreurs `ErrorResponse {code, message, data}`.
- Ignorés sans erreur (documentés) : `withDeliveryReport`, `simNumber`, `deviceId`, paramètres
  `skipPhoneValidation` (la validation est toujours faite) et `deviceActiveWithin`.
- Refusés (400) : `dataMessage`, `mmsMessage`, `isEncrypted: true`, `scheduleAt`.
- **Rationale**: les clients officiels marchent en changeant l'URL de base et les identifiants
  (SC-003). `/3rdparty/v1` inutile : l'URL de base se configure.
- **Alternatives**: format maison (Q format → B), OneAPI, Twilio, SMPP (écartés).

## R3 — Sécurité HTTP sur la boucle locale

- **Decision**: Basic auth sur toutes les routes sauf `/health`, `/openapi.json`, `/docs/*`
  (pages statiques sans données ; Swagger UI envoie l'en-tête via « Authorize »). Comparaison
  en temps constant. En-tête `Host` accepté seulement pour `127.0.0.1:PORT`, `[::1]:PORT`,
  `localhost:PORT` (sinon 421) contre le DNS rebinding. `POST` exige `Content-Type:
  application/json` (une page web ne peut alors pas l'envoyer sans pré-vol CORS, auquel on ne
  répond pas). Corps ≤ 64 Kio (413). Délais du serveur : en-têtes 5 s, lecture 10 s, écriture
  30 s, inactivité 60 s.
- **Rationale**: d'autres utilisateurs de la machine et des pages web ouvertes peuvent joindre
  la boucle locale.

## R4 — Identifiants

- **Decision**: réglages `api.user` (défaut `bsms`) et `api.password` dans la table `setting`
  (base 0600). Au premier `serve`, mot de passe aléatoire (crypto/rand, 20 caractères base62)
  créé s'il manque, et annoncé une fois sur stderr (« identifiants : bsms config get
  api.password »). Modifiables avec `bsms config set` (mot de passe ≥ 12 caractères).
  `config list` masque le mot de passe ; `config get api.password` l'affiche.
- **Rationale**: pas de nouveau fichier secret ; mêmes protections que les contacts.

## R5 — Identifiant de message et anti-doublon

- **Decision**: `id` fourni (1–36 caractères `[A-Za-z0-9_-]`) ou généré (21 caractères base62,
  comme l'app). `id` déjà connu → 409, rien n'est mis en file. Insertion du message et de ses
  SMS dans une seule transaction.
- **Rationale**: comportement officiel (409) ; principe III.

## R6 — Instance unique et détection par la CLI

- **Decision**: `serve` prend un verrou exclusif non bloquant sur `<base>.serve.lock` (à côté
  de la base) et y écrit `{port, poll}`. Verrou tenu → second `serve` refusé (code 1).
  `send --queue` tente le même verrou : libre → `serve` absent → passe 006 ; tenu → lit l'état.
  Le verrou meurt avec le processus (pas d'état périmé).
- **Rationale**: même mécanisme fiable que `transfer.lock`.

## R7 — Réveil de la boucle

- **Decision**: `pass.watch` reçoit un canal `wake` ; l'API y écrit (non bloquant) après chaque
  mise en file : envoi immédiat. Pour les SMS déposés par un autre processus (CLI), `serve`
  sonde la base toutes les 500 ms (`SELECT max(id)`, quasi gratuit) au lieu de 2 s : aucun
  signal ni pid. Délai CLI → `serve` < 0,5 s.
- **Rationale**: `serve` doit pouvoir tourner en conteneur (Podman/Quadlet) : le pid vu par le
  conteneur n'a pas de sens sur l'hôte, et SIGUSR1 envoyé à un mauvais processus le tuerait.
  Le sondage marche à l'identique en conteneur, avec la base montée.
- **Alternatives**: SIGUSR1 au pid de `serve.lock` (dangereux hors espace de pid commun),
  SIGUSR1 vérifié par `/proc` (fragile), FIFO/inotify (plus de code, inotify peu fiable sur
  certains montages).

## R8 — Correspondance des états

| File | API | `error` |
|------|-----|---------|
| `pending`, `sending` | `Pending` | — |
| `sent` | `Processed` (jamais `Sent`/`Delivered`) | — |
| `rejected` | `Failed` | cause |
| `expired` | `Failed` | « expiré » |
| `unknown` | `Processed` (Q → B) | « résultat inconnu : le SMS a peut-être été envoyé, ne pas renvoyer » |
| `cancelled` | `Cancelled` | — |

État du message : `Pending` si un destinataire est en attente, sinon `Failed` si un est en
échec, sinon `Cancelled` si tous sont annulés, sinon `Processed`. Extension `bsms` : par
destinataire `{id: n, state: <état exact>, alias, group}`.

## R9 — Priorité et validité

- **Decision**: entier : ≥ 100 → `urgent`, 1–99 → `high`, ≤ 0 (défaut 0) → `low`. Extension :
  chaîne `"low"|"high"|"urgent"` acceptée. `ttl`/`validUntil` absents → 24 h (comme `--ttl`).
  Instant passé ou `ttl ≤ 0` → 400.

## R10 — OpenAPI et Swagger UI

- **Decision**: `openapi.json` (3.1) écrit à la main, embarqué, servi sur `/openapi.json` ; un
  test vérifie que chaque route du handler y figure et inversement. Swagger UI : fichiers de
  `swagger-ui-dist` 5.x (bundle, css, LICENSE) copiés dans `web/docs/` avec un `index.html`
  pointant `/openapi.json`, version notée dans `web/docs/VERSION` ; servis sur `/docs/`.
- **Rationale**: hors ligne (SC-006), aucune dépendance Go ; `/docs` est aussi le chemin de l'app.
- **Alternatives**: génération d'OpenAPI par annotations (dépendance) ; Redoc (lecture seule).

## R11 — Validation partagée

- **Decision**: extraire de `send` une fonction `prepareRecipients(st, dest)` (numéro normalisé
  ou alias/groupe résolu) et `prepareText(text)` (normalisation, ≤ 3 SMS). L'API résout chaque
  `phoneNumbers[i]`, dédoublonne les numéros (premier gardé), et refuse toute la requête au
  premier destinataire invalide (400, `data.phoneNumber` = la valeur fautive). Pas de
  confirmation de groupe : la requête authentifiée vaut intention explicite (documenté).

## R12 — CLI quand `serve` tourne (décision B)

- **Decision**: `send --queue` sans `--no-poll` : `serve` actif avec envoi → suivi
  de ses propres SMS (relecture de la base toutes les 250 ms) jusqu'à ce qu'ils soient tous
  terminés ou `--timeout` écoulé. Bilan construit sur ses SMS seulement → mêmes codes
  (0/1/3/4) et JSON `poll` + `"via": "serve"`. Affichage : ligne animée « pris en charge par
  bsms serve » dans un terminal. `serve --no-poll` actif → passe 006 normale.

## R13 — Journal et arrêt

- **Decision**: journal de `serve` = `eventLogger` existant (stderr, JSON Lines avec `--json`)
  + une ligne par requête (méthode, motif de route, statut, durée ; jamais de corps ni d'`id` en
  clair dans les erreurs de validation). Ctrl+C/SIGTERM : arrêt des écouteurs
  (`Shutdown`, 5 s), arrêt de la boucle comme `queue poll --watch` ; code 0.

## R14 — Service utilisateur

- **Decision**: README : unité systemd `--user` `bsms-serve.service` (`ExecStart=bsms serve`),
  remplaçant l'exemple `queue poll --watch` comme configuration recommandée.

## R15 — Conteneur (Podman/Quadlet)

- **Decision**: `serve` tourne aussi en conteneur, documenté dans le README : `Network=host`
  (la boucle locale du conteneur est alors celle de l'hôte ; un `-p` publierait vers
  l'interface du conteneur, où `serve` n'écoute pas), sockets D-Bus système et de session
  montés, `UserNS=keep-id`, `~/.config/bsms` monté (base, `serve.lock`, `transfer.lock`
  partagés avec la CLI de l'hôte ; `flock` traverse les montages). Journal : `--json` sur
  stdout, récupéré par `podman logs`/journald.
- **Rationale**: aucune exception au principe I ; aucun pid échangé entre espaces (R7).
