# Research: Mode démo `bsms demo`

Toutes les décisions ci-dessous s'appuient sur le code existant (v0.15.0). Aucune question
technique ne reste ouverte.

## R1 — Téléphone simulé

- **Decision**: un type `simPhone` qui implémente les interfaces existantes `phone` et `session`
  (`phone.go`). `Devices` renvoie un seul appareil fictif, « Téléphone simulé », adresse
  `02:00:00:00:00:00` (adresse administrée localement, jamais attribuée à un vrai appareil).
  `Send` attend un délai tiré entre 1 et 3 s (interrompu par le contexte), puis renvoie `nil`
  (≈ 85 %), `errRefused` (≈ 6 %) ou `errUnknown` (≈ 3 %) ; le reste se répartit en refus de
  session (≈ 6 %, comme un téléphone qui coupe le transfert). Les coupures sont des fenêtres
  planifiées : pendant une fenêtre, `Open` échoue comme un téléphone hors de portée.
- **Rationale**: la passe (`pass.run`, `pass.watch`) traite déjà les refus, les résultats inconnus
  (jamais relancés), les échecs d'ouverture et le délai avant nouvel essai (1 s, 2 s… 30 s). En
  remplaçant seulement le téléphone, la démo suit exactement les règles de la vraie file (FR-010)
  sans code de file parallèle.
- **Coupures et SC-003**: une première coupure de 30 à 60 s survient entre la 2ᵉ et la 3ᵉ minute,
  puis une toutes les 6 à 12 minutes. Ainsi, en 5 minutes, l'état « téléphone injoignable »
  apparaît, et les SMS à échéance courte (R5) expirent pendant la coupure.
- **Hasard**: `math/rand/v2` (bibliothèque standard) avec une source injectable ; les tests
  fixent la graine et ramènent les délais à zéro.
- **Alternatives considered**: simuler au niveau D-Bus/obexd (lourd, inutile) ; écrire directement
  les états en base sans passe (ne montrerait ni la file ni les reprises, et dupliquerait les
  règles).

## R2 — Base de démo : emplacement et marquage

- **Decision**: la démo vit dans un dossier dédié `~/.config/bsms/demo/` (mode 0700) ; la base est
  `~/.config/bsms/demo/bsms.db`. Elle est marquée par un réglage interne `demo = 1`. Une base
  neuve est préparée sous un nom temporaire (`bsms.db.new` : migrations, marquage, identifiants,
  carnet, historique), fermée, puis renommée : un arrêt pendant la préparation ne laisse jamais de base
  non marquée à la place de la base de démo. Ce réglage n'est pas dans
  `knownSettings` : `bsms config` ne peut ni le lire ni le poser. `openStore` charge le marquage
  dans `store.demo`.
- **Refus**: la démo refuse un fichier existant non marqué (« ce fichier n'est pas une base de
  démo ») ; `BSMS_DB` est ignoré par `bsms demo` et `bsms console --demo`, qui ne visent que le
  dossier de démo. Les tests injectent ce dossier par un champ de `app` (`demoDir`).
- **Remise à zéro (`--reset`)**: supprime `bsms.db`, `-wal` et `-shm` du dossier de démo, seulement
  si la base est marquée ou absente, et jamais pendant qu'une démo tourne (verrou de serve tenu).
- **Rationale**: un dossier dédié isole aussi le verrou de transfert (R4) et le verrou de serve ;
  un réglage invisible évite une migration pour toutes les bases.
- **Alternatives considered**: nouvelle table `demo` par migration (migration appliquée à toutes
  les vraies bases pour un seul drapeau) ; nom de fichier seul (un renommage suffirait à tromper
  le garde-fou) ; variable `BSMS_DEMO_DB` (ouvre la porte à désigner la vraie base).

## R3 — Garde-fou : aucune base de démo ne touche le vrai téléphone

- **Decision**: un seul point de contrôle, au début de `pass.run` : si `st.demo` et que le
  téléphone n'est pas un `simPhone`, la passe échoue (`errDemoStore` : « base de démo : aucun envoi
  réel depuis cette base (bsms demo) »). Les commandes qui envoient (`send`, `queue poll`,
  `queue retry` suivi d'une passe…) refusent donc toutes une base de démo, avec code 1 (FR-004).
  Réciproquement, `bsms demo` ne crée jamais le téléphone D-Bus : `newPhone` n'est pas appelé, ce
  que vérifie un test dont `newPhone` échoue.
- **Console**: sur une base de démo, la console remplace son téléphone par un `simPhone` ; une
  passe lancée depuis `bsms console --demo` (démo arrêtée) est donc simulée. Démo en cours, la
  console refuse déjà la passe (`serveSends`, 008).
- **Rationale**: tous les envois passent par `pass.run` (principe VI) ; un garde-fou unique est
  plus sûr que des contrôles commande par commande.
- **Alternatives considered**: contrôle dans chaque commande (oubli possible lors d'une future
  commande).

## R4 — Verrou de transfert

- **Decision**: la passe de la démo prend le verrou de transfert dans le dossier de démo, pas
  dans `~/.config/bsms`. Un envoi réel lancé pendant une démo n'attend donc jamais la démo.
- **Rationale**: le verrou protège le Bluetooth ; la démo n'en utilise pas.

## R5 — Historique fictif

- **Decision**: à la création de la base (sauf `--no-history`), une transaction insère environ
  7 jours d'historique directement dans `sms` (et `api_message` pour une partie), avec des
  horodatages passés : 150 à 400 SMS par jour selon le jour (moins le week-end) et l'heure (pics
  vers 8 h, 12 h et 17 h, presque rien la nuit). Répartition finale : envoyés ≈ 85 %, rejetés
  ≈ 6 %, inconnus ≈ 3 %, expirés ≈ 4 %, annulés (refus des SMS ou annulation) ≈ 2 %. Chaque ligne
  respecte les contraintes du schéma (`deadline > enqueued_at`, `finished_at` ≥ `enqueued_at`,
  segments 1 à 3).
- **Rationale**: le tableau de bord (010) et ses écarts lisent `sms` par `finished_at` ; un
  historique sur 7 jours peuple les barres 24 h et 7 j et les comparaisons (FR-007, SC-001).
  L'insertion directe est instantanée (< 1 s pour ~2 000 lignes) ; rejouer 7 jours de passes ne
  l'est pas.
- **Horloge**: tous les horodatages sont calculés depuis `now` au moment de la création, dans le
  passé ; un recul d'horloge ultérieur ne crée pas d'échéance antérieure à la mise en file.

## R6 — Générateur de trafic

- **Decision**: une goroutine soumet des SMS par le même chemin que l'API (`apiRecipients` puis
  `enqueueMessage`), puis réveille la passe (`wake`), comme une requête `POST /messages`.
  Intervalles exponentiels (processus de Poisson) de moyenne 20 s (`calme`, ≈ 3/min), 6 s
  (`normal`, ≈ 10/min) ou 1,5 s (`charge`, ≈ 40/min). Tirages :
  - destinataire : contact (70 %), numéro fictif hors carnet (15 %), groupe (15 %, rafale) ;
    un contact ayant refusé les SMS est visé environ une fois sur 25 ;
  - priorité : normale 75 %, haute 18 %, urgente 7 % ;
  - échéance : 1 h par défaut, 10 % à 45 s (expirent pendant une coupure, R1) ;
  - texte : banque de textes fictifs en français, dont 15 % longs (2 ou 3 segments) et quelques-uns
    avec un emoji (UCS-2).
- **Refus des SMS**: un contact seul ayant refusé les SMS est rejeté à la mise en file
  (`optOutError`), comme par l'API ; dans un groupe, le membre est mis en file puis annulé à
  l'envoi avec la cause « refus des SMS » (012). Le générateur ne force jamais `ignoreOptOut`.
- **Rationale**: passer par le chemin de l'API garantit que le trafic simulé suit les mêmes
  règles que les SMS de l'utilisateur (US3) et exerce la file réelle.

## R7 — Réutilisation de `serve`

- **Decision**: `a.serve` prend une structure d'options (`serveOptions` : port, poll, `demo`).
  En démo : téléphone `simPhone`, dossier de verrou de la démo, bannière « SIMULATION : aucun SMS
  ne sera envoyé », générateur démarré après l'écoute, champ `simulation` dans `apiServer`. Le
  reste (écoute locale seulement, authentification, verrou un-serve-par-base, arrêt propre sur
  Ctrl-C/SIGTERM avec code 0) est celui de `serve` (FR-014, FR-015).
- **Port**: 8090 par défaut, pour qu'une démo et un vrai `serve` (8080) tournent ensemble. Port
  occupé : même erreur que `serve`, complétée par « choisissez un autre port avec --port ».
- **Identifiants**: `demo` / `demo`, écrits dans les réglages `api.user` et `api.password` de la
  base de démo à sa création ; `apiCredentials` les lit sans changement.
- **Simulation visible**: bandeau sur toutes les pages (gabarit `layout.html`), titre de page
  préfixé « [démo] », et champ `"simulation": true` dans `/health` (le résumé JSON) (FR-006).

## R8 — `bsms demo --console`

- **Decision**: la démo tourne en arrière-plan dans le même processus (serve + générateur), sans
  journal à l'écran (il casserait l'affichage plein écran) ; la console s'ouvre sur une seconde
  connexion à la base de démo. La console ne voit pas, via `PRAGMA data_version`, les écritures de
  sa propre connexion, mais elle voit celles des autres : une seconde connexion lui fait voir le
  trafic simulé sans action (US5-2). Quitter la console annule le contexte de la démo, attend son
  arrêt et sort en code 0 (FR-018). Hors terminal : erreur d'usage (code 2), comme `bsms console`.
- **Bandeau**: la console affiche « SIMULATION » dans l'en-tête dès que `st.demo` ; en
  `demo --console`, la ligne d'état rappelle l'adresse du tableau de bord et les identifiants.

## R9 — `bsms console --demo`

- **Decision**: ouvre la base du dossier de démo au lieu de `BSMS_DB`. Base absente : erreur code 1
  « aucune base de démo : lancez d'abord bsms demo ». La console garde toutes ses actions ; les
  passes sont simulées (R3).

## R10 — Journal

- **Decision**: mêmes événements que `serve`, sans texte ni contact (principe II). En texte,
  chaque ligne commence par « démo · » ; en `--json`, chaque objet porte `"simulation": true`
  (FR-012).

## R11 — Amendement de la constitution

- **Decision**: le principe I n'autorise qu'une exception au port réseau, `bsms serve`. La démo
  ouvre le même port, avec les mêmes garanties (boucle locale, authentification, lancement
  explicite). Amendement MINOR (1.2.0 → 1.3.0) : « `bsms serve` et `bsms demo`, lancés
  explicitement… ». Commit dédié avant l'implémentation, avec sa justification, soumis au
  mainteneur.
- **Alternatives considered**: `bsms serve --demo` (même port, pas d'amendement) : rejeté, car un
  drapeau sur la commande qui envoie de vrais SMS rend la confusion possible ; la commande
  distincte a été retenue à la spécification (choix D).

## R12 — Dépendances

- **Decision**: aucune nouvelle dépendance (`math/rand/v2`, `time`, code existant).
