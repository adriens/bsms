# Research: État réseau du téléphone

Constats de départ : essai du 2027-01-01 (#62) et inspection en lecture seule du poste de
développement (WirePlumber 0.5.13, PipeWire 1.6.2, aucune configuration WirePlumber utilisateur ;
le téléphone est tenu connecté par A2DP et AVRCP).

## R1 — Lire le réseau par le profil mains-libres (HFP, rôle HF)

- **Decision** : bsms enregistre un profil externe BlueZ HFP HF (`ProfileManager1.RegisterProfile`,
  UUID `0000111e-…`, `Role=client`, `AutoConnect=false`) **seulement le temps d'un relevé**,
  demande la connexion (`Device1.ConnectProfile` vers l'AG `0000111f-…`), reçoit le descripteur
  RFCOMM par `Profile1.NewConnection`, dialogue en AT, ferme le descripteur, puis
  `UnregisterProfile`. Une connexion entrante du téléphone pendant cette fenêtre est traitée de la
  même façon.
- **Rationale** : BlueZ (`Battery1`) et PipeWire n'exposent pas le réseau ; HFP le transporte et
  godbus passe les descripteurs (`dbus.UnixFD`) sans cgo. Enregistrer le profil seulement pendant
  le relevé garantit qu'entre deux relevés le poste n'annonce aucun rôle mains-libres (FR-001).
- **Alternatives** : profil enregistré en permanence (le téléphone pourrait s'y connecter à tout
  moment) ; oFono (absent de la plupart des postes, non agnostique) ; demande d'évolution à
  PipeWire (hors périmètre, pas de délai).

## R2 — Dialogue AT sans liaison de service ni audio

- **Decision** : `AT+BRSF=0` (aucune fonction HF : ni négociation de codec, ni appel à trois,
  ni volume), `AT+CIND=?` (correspondance des indicateurs par leur nom), `AT+CIND?` (valeurs), puis
  `AT+COPS=3,0` et `AT+COPS?` (nom de l'opérateur). **Jamais `AT+CMER`** : la liaison de service
  (SLC) n'est pas établie, le téléphone ne peut donc pas router un appel ni ouvrir d'audio (SCO)
  vers le poste ; aucun socket SCO n'est ouvert. Si `call`, `callsetup` ou `callheld` est non nul,
  le relevé est abandonné aussitôt, sans rien conserver (FR-003, cas limite appel). Si `AT+COPS`
  répond `ERROR`, l'opérateur reste vide. Délais : 2 s par commande, 10 s pour le relevé.
- **Rationale** : l'essai #62 a obtenu service, signal, roam, battchg et opérateur avec cette
  séquence. Ne pas finir la SLC est la garantie la plus forte sur les appels (SC-004).
- **Alternatives** : SLC complète puis fermeture (fenêtre où un appel pourrait basculer) ; lecture
  des notifications `+CIEV` (exige la SLC et une connexion maintenue, écartée en clarification).

## R3 — Causes d'un relevé impossible

- **Decision** : `RegisterProfile` refusé (`UUID already registered` / `NotPermitted`) →
  `reserved` ; `ConnectProfile` refusé par le téléphone → `refused` ; téléphone absent, délai
  dépassé → `unreachable` ; appel en cours → pas une erreur (relevé sauté). Chaque cause a sa
  consigne (README, `about`, `setup`).
- **Rationale** : ce sont les trois situations observées ou prévisibles ; la première est la plus
  fréquente (PipeWire tient le rôle HF par défaut).

## R4 — Batterie

- **Decision** : `Battery1.Percentage` de BlueZ quand il existe (précision actuelle), sinon
  `battchg` HFP × 20 %.
- **Rationale** : même source qu'aujourd'hui pour `about` ; HFP comble l'absence de `Battery1`.

## R5 — Stockage : événements du journal existant + colonne `network`

- **Decision** : migration 7 : `ALTER TABLE event ADD COLUMN network TEXT` (JSON de l'état,
  data-model `NetworkState`). Six nouveaux événements (data-model `Événements`), chacun portant
  l'état complet au moment du relevé ; `about` lit le dernier événement dont `network` n'est pas
  nul. Pas de nouvelle table.
- **Rationale** : un seul journal (FR-007), même conservation, même diffusion (`events`, API,
  console, tableau de bord) ; lire le dernier état est une requête indexée sur `seq`.
- **Alternatives** : table `phone_state` (deuxième source à synchroniser avec le journal) ;
  encoder l'état dans `cause` (nettoyé des chiffres, illisible en JSON).

## R6 — Quand consigner (anti-bruit)

- **Decision** : en mémoire de `serve` : dernier état consigné et signal candidat.
  - premier relevé réussi après démarrage → `network_state` ;
  - service 1→0 → `network_lost` ; 0→1 → `network_back` ;
  - opérateur ou itinérance changés → `network_changed` (cause `opérateur` / `itinérance`) ;
  - signal différent du consigné **et identique sur deux relevés successifs** →
    `network_changed` (cause `signal`) ;
  - batterie ≤ seuil alors qu'elle était au-dessus → `battery_low`, réarmé quand elle remonte à
    seuil + 10 points ;
  - sinon rien.
- **Rationale** : SC-002 (quelques dizaines d'événements par jour) ; un signal qui oscille d'une
  barre ne produit rien tant qu'il ne se stabilise pas.

## R7 — Relevé impossible : une fois par cause

- **Decision** : `network_unavailable` (warn, cause `reserved`/`refused`/`unreachable`) consigné
  quand la cause apparaît ou change ; rien tant qu'elle dure ; un relevé réussi la réarme.
  Nouvel essai à chaque période ; aucun effet sur l'envoi ni la relève (FR-008).

## R8 — Boucle de `serve`

- **Decision** : `networkLoop` calqué sur `inboxLoop` (`tick`, `loop`, `health`) : réglages
  `network.enabled` (vrai par défaut), `network.interval` (5m, minimum 1m), `network.battery_low`
  (20, de 5 à 50). Un relevé est repoussé si un envoi est **en cours** (`yield`) ; il
  n'utilise pas le verrou de transfert MAP (canal distinct). Seul le téléphone retenu par
  `serve` est relevé.
- **Écart à l'implémentation** : un SMS seulement **en attente** ne repousse pas le relevé.
  Sinon, un SMS qui réessaie contre un téléphone injoignable bloquerait le relevé
  indéfiniment, alors que c'est justement là qu'il renseigne (réseau perdu).
- **Rationale** : même modèle que la relève, déjà éprouvé ; le SMS reste prioritaire
  (principe VI).

## R9 — `about` : lignes réseau et audio

- **Decision** :
  - réseau : dernier événement porteur d'état (requête en lecture seule, dans le budget de
    800 ms) → « Opérateur · ▂▄▆█ 4/5 · itinérance · il y a 2 min » ; ancien si plus de
    3 × `network.interval` ; sans état : conseil `bsms serve` ; dernier événement
    `network_unavailable` plus récent que le dernier état → « indisponible » + consigne.
  - audio : parcours de `/proc/*/comm` des processus de l'utilisateur, à la recherche de
    `pipewire`, `wireplumber`, `pipewire-media-session`, `pulseaudio` ; version par
    `runVersion` sur `/proc/<pid>/exe` (300 ms, en parallèle) ; « aucun serveur audio » sinon ;
    suffixe « mains-libres libre/réservé » d'après le dernier relevé.
- **Rationale** : local, rapide, sans bureau ni D-Bus audio ; même technique que dbus-daemon.

## R10 — `bsms setup` : libérer le profil mains-libres

- **Decision** : nouvelle condition facultative `network` après `access` (résultat `warn` si
  absente, jamais bloquante). `setup` tente un relevé ; si `reserved` **et** WirePlumber ≥ 0.5 en
  cours **et** aucune configuration utilisateur ne fixe déjà `bluez5.roles` **et**
  `systemctl --user` disponible **et** terminal : explication + « Libérer le profil
  mains-libres ? [o/N] ». Sur « o » : écriture de
  `~/.config/wireplumber/wireplumber.conf.d/51-bsms-reseau.conf` :

  ```text
  # Écrit par bsms setup : le poste n'est plus kit mains-libres, bsms lit le réseau du téléphone.
  # Supprimer ce fichier puis « systemctl --user restart wireplumber » pour revenir en arrière.
  monitor.bluez.properties = {
    bluez5.roles = [ a2dp_sink a2dp_source bap_sink bap_source hfp_ag ]
  }
  ```

  (rôles par défaut de PipeWire moins `hfp_hf`), `systemctl --user restart wireplumber`, attente
  de la reconnexion (`connect`, 15 s), nouveau relevé. Sinon : consigne seulement.
- **Rationale** : configuration utilisateur, sans sudo, réversible, identique sous tout bureau.
  Ne rien écraser : une configuration existante des rôles est celle de l'utilisateur.
- **Alternatives** : WirePlumber 0.4 (Lua) : consigne seulement ; modifier `/etc` (sudo, refusé).
- **Constat réel (T030)** : après la relance, le téléphone ne revient pas de lui-même et peut
  encore sembler connecté un instant avant de tomber. `setup` laisse donc la relance se poser
  (2 s), puis appelle `Device1.Connect`, encore jusqu'à 15 s : le téléphone reste ensuite
  connecté (A2DP/AVRCP), et un relevé fait pendant la connexion (< 1 s) ne la coupe pas.
- **Numéro du téléphone** : seul `setup` passe un contexte demandant `AT+CNUM` (lecture seule,
  facultative : une liste vide ou `ERROR` ne change rien au relevé). Le numéro n'entre jamais
  dans `networkState`, le journal, l'API ni `--json` ; il ne sert qu'à l'exemple final.

## R11 — Mode démo

- **Decision** : le faux téléphone de démo implémente la lecture : « Démo Télécom », signal 4,
  service, pas d'itinérance, batterie 76 %, avec une perte de réseau ponctuelle dans le trafic de
  démo pour montrer les événements.

## R12 — Testabilité

- **Decision** : interface optionnelle `netReader` (`readNetwork(ctx, addr) (networkState,
  error)`), comme `btSetup` en 018 ; `dbusPhone` l'implémente (fichier `network_bluez.go`). Le
  dialogue AT est une fonction pure sur un `io.ReadWriter`, testée avec des transcriptions
  fictives (dont appel en cours, `ERROR`, délai). Détection de changement testée sur des suites
  d'états. Écriture de la configuration WirePlumber testée dans un `HOME` temporaire, commandes
  `systemctl` remplacées par une sonde.
