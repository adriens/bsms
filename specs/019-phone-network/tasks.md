---
description: "Tâches de l'état réseau du téléphone"
---

# Tasks: État réseau du téléphone

**Input**: `specs/019-phone-network/` (plan.md, spec.md, research.md, data-model.md, contracts/cli.md, contracts/api.md, quickstart.md)

**Tests**: demandés (constitution IV, SC-001 à SC-005) : écrits avant le code de chaque histoire,
avec le lecteur réseau simulé `netReader`, des transcriptions AT fictives et un `HOME`
temporaire, sans aucun effet réel.

## Format : `[ID] [P?] [Story] Description`

## Phase 1 : Setup

- [X] T001 Créer `network.go`, `network_at.go`, `network_bluez.go`, `audio.go` et les tests `network_test.go`, `network_at_test.go`, `audio_test.go` (paquet `main`) et vérifier `go build ./...`

---

## Phase 2 : Fondations (bloquant)

- [X] T002 Définir `networkState` dans `network.go` selon data-model.md (`NetworkState.service`, `NetworkState.signal`, `NetworkState.roaming`, `NetworkState.operator`, `NetworkState.battery`, `NetworkState.at`) avec balises JSON `omitempty` pour `operator`/`battery`, l'erreur typée `networkError{cause}` (`reserved`, `refused`, `unreachable`, research R3) et l'interface optionnelle `netReader` (`readNetwork(ctx, addr) (networkState, error)`, R12)
- [X] T003 Migration 7 dans `store.go` : `ALTER TABLE event ADD COLUMN network TEXT` (data-model.md « Migration 7 ») ; champ `Network *networkState` (`json:"network,omitempty"`) dans `event` (`queue.go`) ; écriture et lecture JSON dans `insertEvent` et les requêtes d'événements de `journal.go`
- [X] T004 Ajouter au catalogue de `journal.go` (`eventNames`, `eventKinds`, libellés, symboles) les six événements du tableau « Événements » de data-model.md (28 au total) ; rendu texte de `bsms events` (`events_cli.go`) : résumé de l'état après le libellé (contracts/cli.md)
- [X] T005 Réglages dans `contacts.go` / `contacts_cli.go` : `network.enabled`, `network.interval`, `network.battery_low` selon data-model.md « Réglages » (validation, valeurs par défaut, liste et complétion)
- [X] T006 Tests fondations : migration 7 sur une base v6 sans perte (`store_test.go`), événement avec et sans `network` relu à l'identique, catalogue de 28 événements, validation des trois réglages (hors bornes → erreur)

**Checkpoint** : le journal sait porter un état réseau ; les histoires peuvent commencer.

---

## Phase 3 : User Story 1 – Le réseau du téléphone consigné dans le journal (P1) 🎯 MVP

**Goal** : `serve` relève l'état toutes les `network.interval` et consigne seulement les changements notables.

**Independent Test** : faux `netReader` dont le réseau varie → le journal contient exactement `network_state`, `network_lost`, `network_back`, sans doublon ni donnée personnelle.

### Tests (écrits d'abord)

- [X] T007 [P] [US1] Tests du dialogue AT dans `network_at_test.go` : transcription complète (`+CIND: (...)` dans un ordre quelconque, `+CIND?`, `+COPS: 0,0,"Démo Télécom"`) → état ; COPS `ERROR` → opérateur absent ; call/callsetup/callheld ≠ 0 → abandon sans état ; délai de 2 s par commande ; jamais `AT+CMER` envoyé ; opérateur nettoyé (imprimables, 32 au plus, `NetworkState.operator`) ; `battchg` × 20 (`NetworkState.battery`) ; `signal` borné 0-5 et 0 sans service (`NetworkState.signal`)
- [X] T008 [P] [US1] Tests des règles dans `network_test.go` : premier relevé → `network_state` ; même état → rien (SC-002) ; service 1→0→1 → `network_lost` puis `network_back` ; opérateur et itinérance → `network_changed` avec `cause` ; signal seulement si stable sur 2 relevés ; `battery_low` une fois, réarmé à seuil + 10 ; erreur → aucun état inventé ; aucune donnée d'appel, numéro, nom ni adresse dans le JSON (SC-005)

### Implementation

- [X] T009 [US1] Dialogue AT pur dans `network_at.go` (R2) : `AT+BRSF=0`, `AT+CIND=?`, `AT+CIND?`, `AT+COPS=3,0`, `AT+COPS?` sur un `io.ReadWriter` avec délais, analyse des indicateurs par nom, abandon si appel
- [X] T010 [US1] `dbusPhone.readNetwork` dans `network_bluez.go` (R1, R3) : export `org.bluez.Profile1` (`NewConnection` → `dbus.UnixFD` → `os.File`, `RequestDisconnection`, `Release`), `ProfileManager1.RegisterProfile` (HF, Role client, AutoConnect false) le temps du relevé, `Device1.ConnectProfile`, dialogue T009, fermeture du fd, `DisconnectProfile` si besoin, `UnregisterProfile` par contexte détaché ; batterie par `Battery1` d'abord (R4) ; erreurs → `networkError` ; relevé ≤ 10 s ; jamais de déconnexion du téléphone (FR-003b)
- [X] T011 [US1] Règles de consignation dans `network.go` (R6, data-model.md « État en mémoire ») : fonction pure `(état mémoire, relevé ou erreur, seuil) → événements`
- [X] T012 [US1] `networkLoop` dans `network.go` sur le modèle de `inboxLoop` (`inbox_fetch.go`) : période `network.interval`, premier relevé au démarrage, `yield` pendant un envoi ou des SMS en attente, désactivé si `network.enabled` faux ou si le téléphone n'implémente pas `netReader` ; branchement dans `serve.go`
- [X] T013 [US1] État faux pour la démo dans `demo_phone.go` (R11 : « Démo Télécom », signal 4, batterie 76) et variation dans `demo_traffic.go` si le trafic démo simule les événements

**Checkpoint** : `bsms events --name network_lost` montre les pertes de réseau.

---

## Phase 4 : User Story 2 – `bsms about` affiche le réseau (P1)

**Goal** : ligne « réseau » tirée du dernier événement qui porte un état, sans contacter le téléphone.

**Independent Test** : base contenant un `network_state` → `about` affiche opérateur, barres, âge ; `--json` partie `network`.

- [X] T014 [US2] Tests dans `about_test.go` : chaque variante du tableau « réseau » de contracts/cli.md (normal, itinérance, pas de service, ancien > 3 périodes, aucun état, désactivé) ; `--mask` garde l'opérateur ; `--json` partie `network` avec `stale` ; `about` < 1 s sans lecture réseau (SC-003)
- [X] T015 [US2] Lecture du dernier événement portant `network` et du dernier `network_unavailable` postérieur dans `about_snapshot.go` (partie `network`, forme `part`) ; calcul `stale` à partir de `network.interval`
- [X] T016 [US2] Ligne « réseau » dans `about_render.go` : barres `▂▄▆█` selon `NetworkState.signal`, itinérance, « il y a … », « ancien : » (contracts/cli.md)

**Checkpoint** : US1 + US2 = demande #62 satisfaite.

---

## Phase 5 : User Story 3 – Relevé impossible, explication claire (P2)

**Goal** : cause expliquée une seule fois dans le journal, dans `about`, et libération proposée par `setup`.

**Independent Test** : faux `netReader` qui renvoie `reserved` → un seul `network_unavailable` ; `about` « indisponible : profil mains-libres réservé (bsms setup) » ; `setup` dans un `HOME` temporaire écrit la configuration seulement après « o ».

- [X] T017 [US3] Tests dans `network_test.go` et `about_test.go` : même cause répétée → un seul `network_unavailable` ; cause changée → nouvel événement ; relevé réussi ensuite → état consigné sans redémarrage ; envois et relève non affectés ; lignes « réservé » et « refusé » de `about`
- [X] T018 [US3] Tests dans `setup_test.go` : condition `network` en `ok`/`warn`, jamais dans `complete` ni le code de sortie (data-model.md « Condition network ») ; offre seulement si réservé + WirePlumber ≥ 0.5 + pas de `bluez5.roles` utilisateur + `systemctl --user` + interactif (R10) ; « o » → fichier `51-bsms-reseau.conf` écrit dans le `HOME` temporaire, relance simulée, nouveau relevé ; autre réponse ou non interactif → rien écrit
- [X] T019 [US3] Consignation de `network_unavailable` par cause dans `network.go` (R7) et `/health.network` (`enabled`, `last_read`, `last_error`, `state`) dans `api.go`
- [X] T020 [US3] Variantes « indisponible » de la ligne réseau dans `about_render.go` (contracts/cli.md)
- [X] T021 [US3] Dans `audio.go` : détection des rôles utilisateur existants (`~/.config/wireplumber/wireplumber.conf.d/*.conf`), écriture de `51-bsms-reseau.conf` (R10), relance par `systemctl --user restart wireplumber` (remplaçable dans `probes`), attente de reconnexion ≤ 15 s
- [X] T022 [US3] Condition `network` après `access` dans `setup.go` et parcours de libération interactif (texte de contracts/cli.md, [o/N]) ; `btSetup` étendu ou `netReader` réutilisé pour le relevé de vérification

**Checkpoint** : un poste par défaut obtient une explication et, sur confirmation, un relevé fonctionnel.

---

## Phase 6 : User Story 4 – `bsms about` affiche la pile audio (P3)

**Goal** : ligne « audio » : serveur, gestionnaire, versions, profil mains-libres.

**Independent Test** : faux `/proc` avec `pipewire` et `wireplumber` → « PipeWire 1.6.2 · WirePlumber 0.5.13 » ; sans processus → « aucun serveur audio ».

- [X] T023 [US4] Tests dans `audio_test.go` / `about_test.go` : PipeWire + WirePlumber, PulseAudio seul, pipewire-media-session, aucun serveur ; versions par faux `runVersion` ; `mains-libres libre/réservé` selon le dernier relevé (`AudioStack.handsfree`) ; `--json` partie `audio` (data-model.md `AudioStack.server`, `AudioStack.manager`)
- [X] T024 [US4] Détection dans `audio.go` (R9) : parcours de `/proc/*/comm` via `procRoot`, versions par `runVersion` sur `/proc/<pid>/exe` en parallèle, dans le budget de `about`
- [X] T025 [US4] Partie `audio` dans `about_snapshot.go` et ligne « audio » dans `about_render.go`

---

## Phase 7 : Polish

- [X] T026 [P] `openapi.json` : `network` dans Event (NetworkState), six noms dans l'énumération, `network` dans Health (contracts/api.md)
- [X] T027 [P] README.md : événements réseau, lignes « réseau » et « audio » de `about`, réglages `network.*`, section profil mains-libres (cause, libération par `bsms setup`, retour arrière), agnostique du bureau
- [X] T028 [P] Aide des commandes : `events --help` (28 événements), `about`, `setup`, `config`
- [X] T029 `gofmt`, `go vet`, `go test -p 1 ./...` et `CGO_ENABLED=0 go build`
- [X] T030 Expériences réelles en lecture seule (identifiants masqués) : UUID de `ConnectProfile` (AG ou HF), réponse COPS sans CMER, durée avant fermeture RFCOMM ; ajuster T010 si besoin
- [ ] T031 Validation manuelle selon quickstart.md — étapes 1 à 3 validées sur un vrai téléphone (2027-01-01 : libération, relevé `network_state`, ligne réseau, téléphone resté connecté) ; étapes 4 à 8 (musique 30 min, appels, mode avion, retour arrière, SSH) à faire à la main

## Phase 8 : Retours du premier essai réel

- [X] T032 `setup.go` : après la relance de WirePlumber, demander la connexion jusqu'à ce qu'elle tienne (`waitConnected`, `audioSettle`), test dans `setup_test.go`
- [X] T033 [P] `network_at.go` : `AT+CNUM` sur demande (`withOwnNumber`, `ownNumber`) ; `setup.go` : exemple final avec le numéro du téléphone (FR-016), tests
- [X] T034 [P] `wizard.go` : réponse d'une touche en mode brut (`confirmKey`, `keyAnswer`), lecture octet par octet ; `setup.go` : choix du téléphone adapté (FR-017), `TestConfirmKey`
- [X] T035 [P] `setup.go` : fin des adresses Bluetooth masquée (FR-018), tests ; README et aide de `setup`
- [X] T036 Réglage `phone.number` (`contacts.go`, `contacts_cli.go`) ; `setup.go` le demande s'il manque (`askNumber`) et l'utilise pour l'exemple final (FR-016), `TestSetupPhoneNumber`
- [X] T037 Indicatif proposé par `setup` (FR-019) : MCC lu dans `network_at.go` (`phoneIdentity`), tables et fuseau dans `country.go`, `askCountry` dans `setup.go` ; `TestATNetworkMCC`, `TestCountryGuess`, `TestSetupCountry`
- [X] T038 Ligne `numéro` de `bsms about` (FR-020) : `numberInfo` et `readNumberInfo` (`about_snapshot.go`), rendu (`about_render.go`), `formatNumber`/`maskFormatted`/`numberCountry` avec `nyaruka/phonenumbers` (`country.go`) ; `TestNumberFormat`, `TestAboutNumber`, `TestRenderAbout`
- [X] T039 Reconnexion (FR-021) : `reconnectLoop` (`reconnect.go`), `isConnected` (`setup_bluez.go`), réglage `phone.reconnect` (`contacts.go`), réveil de la file, de la relève et du relevé (`serve.go`, `inbox_fetch.go`, `network.go`), `network_state` au retour (`networkWatch.observe`) ; `TestReconnectLoop`, `TestNetworkWatchRules` ; README, aides de `serve` et `config`
- [X] T040 [P] Date ISO sur chaque ligne de `serve` (`logs.go`) et de `bsms events` (`events_cli.go`) (FR-022), `TestLogSink`
- [X] T041 Verrou du relevé (`acquireNetworkLock`, `lock.go`, `network_bluez.go`), fichier de bsms ignoré (`userRoles`, `audio.go`), « Libérer » en `[O/n]` (`setup.go`) (FR-023) ; `TestNetworkLock`, `TestSetupNetwork` ; README, aide de `setup`

---

## Dependencies

- Phase 1 → Phase 2 → US1 → US2 (lit les événements de US1) ; US3 dépend de US1 (boucle) et US2 (ligne) ; US4 indépendante après Phase 2 (sauf `handsfree`, qui lit le dernier relevé).
- Dans une histoire : tests → `network_at.go` / `network_bluez.go` / `audio.go` → `network.go` → `about_*` / `setup.go` / `serve.go`.

## Parallel Examples

- US1 : T007 et T008 (fichiers de test distincts), puis T009 pendant la préparation de T010.
- US4 : T023-T025 en parallèle de US3.
- Polish : T026, T027, T028.

## Implementation Strategy

MVP = Phases 1-4 (journal + ligne réseau) ; puis explication et libération (US3), pile audio (US4),
polish et expériences réelles. Un commit par phase, release v0.24.0 seulement sur « go ».
