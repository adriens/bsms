# Research: `bsms about` façon fastfetch (016)

Sources :
- code existant de bsms : `about.go`, `obex.go` (`Devices`), `cli.go` (`pickDevice`), `serve.go`
  (`readServeState`), `demo.go` (`isDemoDB`), `store.go` (schéma, `schema_version`),
  `journal.go`, `mask.go`, `live.go` (largeur du terminal) ;
- API D-Bus de BlueZ 5 (`org.bluez.Adapter1`, `Device1`, `Battery1`) ;
- poste de développement (Ubuntu 26.04, BlueZ 5.85, `/usr/libexec/bluetooth/bluetoothd`).

## R1 — Un instantané collecté en parallèle, sous un délai global

- **Decision** : `collectSnapshot(ctx)` lance une collecte par domaine dans sa goroutine :
  - système ;
  - Bluetooth (adaptateur, téléphone et batterie en un seul appel) ;
  - version de BlueZ ;
  - base (avec la file, les reçus, le journal et le service).

  Le contexte global expire à 800 ms. Une partie qui n'a pas répondu à temps est marquée
  indisponible (« délai dépassé ») ; les autres s'affichent normalement. Le build est connu
  immédiatement.
- **Rationale** : SC-001 impose moins d'une seconde, animation comprise. Les sources lentes (D-Bus
  qui ne répond pas, base verrouillée) ne doivent pas s'additionner. 800 ms laissent la marge du
  rendu.
- **Alternatives** :
  - collecte séquentielle avec un délai par source : le total peut dépasser une seconde ;
  - pas de délai : un BlueZ bloqué figerait la commande (US2).

## R2 — Lire la base sans la créer, la migrer ni la modifier

- **Decision** : ne pas passer par `openStore` (qui crée, migre et nettoie). Ouvrir la base en
  lecture seule, comme `isDemoDB` : DSN `mode=ro`, plus `immutable=1` quand il n'y a pas de
  fichier `-wal` (aucune écriture en cours : on ne crée ni `-shm` ni `-wal`), et
  `busy_timeout` court (200 ms). Factoriser le DSN de `isDemoDB` dans un `openReadOnly(path)`
  partagé.
  - Chemin : celui de `defaultStore` (`BSMS_DB`, sinon `~/.config/bsms/bsms.db`), factorisé dans
    `storePath()`.
  - Base absente (`storeMissing`) : rien n'est ouvert, les lignes disent « pas encore de base ».
  - La version de schéma se lit dans `schema_version`. Chaque requête vérifie d'abord que sa
    table existe (`sqlite_master`) : une base ancienne (avant 013 ou 015) s'affiche sans erreur,
    avec le conseil « sera mise à jour au prochain usage » si la version est inférieure à
    `len(migrations)`.
- **Rationale** : FR-004 interdit de créer, migrer ou modifier la base. La lecture seule WAL ne
  bloque jamais l'écrivain (US2 §3).
- **Alternatives** :
  - `withExistingStore` : elle migre et lance `cleanup()`, ce qui écrit ;
  - un `store` en lecture seule : trop de code pour quatre requêtes de comptage.

## R3 — Bluetooth : un seul `GetManagedObjects`, sans contacter le téléphone

- **Decision** : nouvelle méthode facultative du téléphone, détectée par assertion de type :
  `bluetoothInfo(ctx) (btInfo, error)`.
  - `dbusPhone` l'implémente avec un seul appel `GetManagedObjects` à BlueZ, qui renvoie :
    - l'adaptateur (`Adapter1` : `Name` ou `Alias`, `Powered`) ;
    - les appareils compatibles (`Device1` appairés avec l'UUID MAP, comme `Devices`) ;
    - leur `Battery1.Percentage` s'il existe.
  - `simPhone` (démo) renvoie un adaptateur et un téléphone fictifs.
  - Le `fakePhone` des tests l'implémente à la demande ; s'il ne l'implémente pas, le domaine
    Bluetooth est indisponible.
  - Le téléphone retenu suit la règle de `pickDevice`, sans erreur :
    - `--device`/`BSMS_DEVICE` s'il est défini ;
    - sinon l'unique appareil compatible ;
    - sinon aucun (« 2 téléphones compatibles : précise --device »).
- **Rationale** : ce sont des propriétés déjà en cache dans BlueZ : lire `Connected` et
  `Percentage` n'établit aucune connexion (FR-003). Un seul appel D-Bus tient dans le délai de R1.
  La batterie n'est connue que si le téléphone l'a publiée (HFP/BAS) : sinon, rien n'est affiché
  (clarification 5).
- **Alternatives** :
  - `Devices` puis des appels séparés : plus d'allers-retours, et l'adaptateur n'y est pas ;
  - `bsms check` : il ouvre une session MAP, ce qui contacte le téléphone (exclu).

## R4 — Version de BlueZ

- **Decision** : lancer `bluetoothd --version` (processus local, délai de 300 ms). On cherche
  successivement :
  1. `/usr/libexec/bluetooth/bluetoothd` ;
  2. `/usr/lib/bluetooth/bluetoothd` ;
  3. `bluetoothd` dans le `PATH`.

  Si rien ne répond, on affiche « BlueZ » sans version. Le chemin de recherche est une variable,
  pour les tests.
- **Rationale** : BlueZ n'expose pas sa version par D-Bus. Le binaire est toujours présent avec
  la pile. Ce n'est ni un accès réseau, ni un contact avec le téléphone.
- **Alternatives** :
  - interroger le gestionnaire de paquets (dpkg/rpm) : lent et dépendant de la distribution ;
  - ne pas afficher la version : moins utile pour les avis de compatibilité (#43).

## R4b — obexd, D-Bus et godbus

- **Decision** :
  - **obex** : sur le bus de session, `NameHasOwner("org.bluez.obex")` → `actif`. Sinon, si le
    nom figure dans `ListActivatableNames` → `démarrable à la demande`. Sinon → absent, avec le
    conseil `absent : installe bluez-obexd (aucun envoi possible)`. Pas de bus de session →
    `pas de bus de session (SSH ?) : aucun envoi possible`. obexd n'a pas d'option `--version` :
    on n'affiche pas de version (elle suit celle de BlueZ).
  - **d-bus** : on note si le bus système et le bus de session répondent. Le démon est identifié
    par `GetConnectionUnixProcessID("org.freedesktop.DBus")` sur le bus système, puis
    `/proc/<pid>/comm` (`dbus-daemon` ou `dbus-broker`, lisible sans droits, contrairement à
    `/proc/<pid>/exe`). Sa version vient de `/usr/bin/<comm> --version` (délai 300 ms, chemin en
    variable pour les tests), sinon le nom seul.
  - **godbus** : version du module `github.com/godbus/dbus/v5` lue dans
    `debug.ReadBuildInfo().Deps` ; `—` si absente (binaire sans informations de build).
  - Une sonde `probeBuses(ctx)` dans `about_snapshot.go` ouvre elle-même les deux bus, séparément
    de `bluetoothInfo` (R3) : si le bus système tombe, obex et le bus de session restent
    affichés. La fonction est une variable, remplacée dans les tests ; `simPhone`/la démo ne
    l'influencent pas (ce sont les vrais bus de la machine).
- **Rationale** : ce sont les trois maillons entre bsms et le téléphone : obexd fait les envois
  MAP (obex.go), D-Bus transporte tout, godbus est la bibliothèque utilisée. Un obexd absent est
  la première cause d'échec d'envoi. Tout est local, sans contact avec le téléphone (FR-003).
- **Alternatives** :
  - `dbus-daemon --version` pris dans le `PATH` : peut donner un autre binaire que le démon
    réellement en marche (ex. Linuxbrew 1.16.6 contre système 1.16.2 ici) ;
  - une seule ligne « pile » compacte : refusée par l'utilisateur au profit d'un bloc.

## R5 — Système, utilisateur et machine

- **Decision** :
  - distribution : `PRETTY_NAME` de `/etc/os-release`, sinon `/usr/lib/os-release`, sinon
    indisponible ;
  - noyau : `syscall.Uname` (`Release`) ;
  - machine : `os.Hostname` ;
  - utilisateur : `os/user.Current()`, en pur Go avec `CGO_ENABLED=0`, sinon `$USER`.

  Les chemins sont des variables, pour les tests.
- **Rationale** : bibliothèque standard uniquement (principe V), pas de sous-processus.
- **Alternatives** : `uname -r` ou `lsb_release` : des sous-processus inutiles.

## R6 — État du service, sans joindre son port

- **Decision** :
  - en marche : `readServeState(path)` (verrou partagé non bloquant sur `<db>.serve.lock`, et port
    lu dans le fichier). Un verrou libre veut dire arrêté, même si le fichier existe après un arrêt
    brutal (FR-012) ;
  - « depuis » : date du dernier événement `started` ou `stopped` du journal (015) pour la file de
    la base ;
  - sans journal : la durée est omise ;
  - un service en marche affiche `en marche · 127.0.0.1:<port> · depuis 2 h` ; arrêté :
    `arrêté depuis 3 j`, ou seulement `arrêté`.
- **Rationale** : le noyau libère le verrou si le processus meurt, donc aucun faux « en marche ».
  Aucun port n'est ouvert ni joint : conforme au principe I. C'est aussi le premier usage du
  journal 015 par une autre commande.
- **Alternatives** : `GET /health` sur le port lu dans le verrou. Cela joint un port réseau,
  demande les identifiants et n'apporte rien de plus.

## R7 — Mise en page : logo à gauche, lignes à droite

- **Decision** :
  - largeur : `term.GetSize` sur la sortie standard (déjà utilisé par `live.go`) ; hors terminal,
    80 colonnes ;
  - 60 colonnes ou plus : `lipgloss.JoinHorizontal(Top, grandLogo, "   ", lignes)` ;
  - moins de 60 : logo compact actuel (`aboutLogo`, 4 lignes) puis les lignes dessous ;
  - les valeurs sont tronquées avec « … » pour que chaque ligne tienne dans la largeur (FR-007,
    SC-004) ;
  - clés alignées sur la plus longue, en couleur (violet) ; valeurs en couleur par défaut ;
  - état : vert (connecté, en marche), jaune (éteint, arrêté), gris (« — ») ;
  - en-tête `utilisateur@machine` en gras, souligné par une ligne `─` de même largeur ;
  - palette : deux rangées de blocs `███` dans les couleurs du thème, omise sans couleur.
- **Rationale** : c'est la présentation de fastfetch, qui se lit d'un coup d'œil. lipgloss est
  déjà utilisé : aucune dépendance nouvelle.
- **Alternatives** : un tableau encadré, comme la carte actuelle. Ce n'est pas le style demandé
  (clarification 1).

## R8 — Grand logo

- **Decision** : symbole Bluetooth (ᛒ) dessiné sur environ 12 lignes et 18 colonnes, avec des
  blocs et demi-blocs Unicode, en bleu Bluetooth `#0082FC`. Dessous, le logo « bsms » en
  dégradé violet-rose (`gradient`, réutilisé), soit 14 lignes en tout, à la hauteur des lignes
  d'information. Hors couleur, le même dessin sans séquence d'échappement.
- **Rationale** : c'est la clarification 3, et cela reprend l'identité actuelle (PR #51).
- **Alternatives** : le logo de 4 lignes, qui laisserait un vide sous lui (clarification 3).

## R9 — Animation pendant la collecte

- **Decision** :
  - la collecte démarre avant le programme bubbletea ; l'animation existante tourne ;
  - un `snapshotMsg` arrive quand la collecte est finie ;
  - l'animation s'arrête au premier des trois cas :
    - collecte finie et au moins 300 ms d'animation écoulés (sinon l'affichage clignote) ;
    - une touche ;
    - 1 s écoulée.
  - la traversée de la bulle est recalée sur cette durée : la bulle arrive quand les données
    sont prêtes (« ✓✓ livré »), sans l'attente fixe actuelle de 9 images ;
  - hors terminal, avec `TERM=dumb` ou `NO_COLOR` : pas d'animation.
- **Rationale** : c'est la clarification 2 (au plus environ 1 s au total, pas de durée fixe). Le
  plancher de 300 ms évite un éclair illisible quand tout est prêt en 20 ms.
- **Alternatives** :
  - garder les ≈ 1,4 s actuels : contredit SC-001 ;
  - supprimer l'animation : écarté par la clarification 2.

## R10 — JSON rétrocompatible

- **Decision** :
  - tous les champs actuels de `buildInfo` restent à la racine, inchangés ;
  - s'y ajoutent `system`, `bluetooth`, `phone`, `database`, `queue`, `inbox`, `serve` et
    `journal`, chacun avec `available` (booléen) et, s'il est faux, `reason` (texte français) ;
  - les valeurs inconnues sont omises, jamais inventées ;
  - `bsms version --json` ne change pas, car il ne renvoie que `buildInfo`.
- **Rationale** : FR-009 et SC-005 (les scripts existants lisent `version` à la racine).
- **Alternatives** :
  - tout imbriquer sous `build` : casse les scripts ;
  - des valeurs nulles : moins lisible qu'`available`/`reason`.

## R11 — Confidentialité

- **Decision** :
  - le chemin de la base s'affiche toujours avec `~` à la place du dossier personnel, avec ou sans
    `--mask` : il ne révèle pas le nom d'utilisateur ;
  - avec `--mask`, dans l'affichage seulement :
    - le nom du téléphone devient « téléphone masqué » ;
    - l'adresse passe par `display.mac` ;
    - `utilisateur@machine` devient `•••@•••` ;
  - le JSON reste complet (014) ;
  - aucune requête ne lit de numéro, de texte ni de contact : uniquement des `count(*)`, des
    états et des dates (FR-011 par construction) ;
  - les noms d'événements du journal sont ceux du catalogue (015), sans données.
- **Rationale** : c'est le même modèle que 014, et le dépôt est public (principe II).
- **Alternatives** : masquer aussi dans le JSON. Ce serait contraire à 014, où le JSON reste
  complet.
