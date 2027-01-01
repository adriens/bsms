# Research: Assistant d'installation (`bsms setup`)

## R1. Gestionnaire d'appairage (agent BlueZ) indépendant du bureau

- **Decision**: pendant `bsms setup`, bsms exporte un objet `org.bluez.Agent1` sur le bus système,
  l'enregistre avec `AgentManager1.RegisterAgent(path, "KeyboardDisplay")` puis
  `RequestDefaultAgent(path)`. En quittant (y compris Ctrl+C), `UnregisterAgent(path)` ; si le
  processus meurt, la déconnexion du bus le retire aussi.
- **Rationale**: c'est l'interface standard de BlueZ, utilisée par `bluetoothctl`, KDE (bluedevil),
  GNOME et blueman : elle ne dépend d'aucun bureau (FR-007b). Vérifié dans `src/agent.c` de BlueZ :
  les agents par défaut forment une file (`default_agents`) ; `RequestDefaultAgent` pousse en tête
  et `remove_default_agent` rend la main à l'agent précédent. Le gestionnaire du bureau, s'il existe,
  reprend donc la main tout seul (FR-007a). Sans bureau, bsms est simplement le seul agent.
  `KeyboardDisplay` couvre tous les cas : confirmation de code (`RequestConfirmation`), code affiché
  (`DisplayPasskey`, `DisplayPinCode`) ou à saisir (`RequestPasskey`, `RequestPinCode`).
- **Méthodes**:
  - `RequestConfirmation(dev, passkey)` : affiche le code sur 6 chiffres, demande « Le même code
    s'affiche-t-il sur le téléphone ? » ; seul « o »/« oui » accepte, sinon
    `org.bluez.Error.Rejected`.
  - `DisplayPasskey`/`DisplayPinCode` : affiche le code à saisir sur le téléphone.
  - `RequestPasskey`/`RequestPinCode` : demande le code affiché par le téléphone.
  - `RequestAuthorization`, `AuthorizeService` : acceptés seulement pour le téléphone en cours
    d'appairage ; rejetés pour tout autre appareil.
  - `Cancel`, `Release` : abandonnent la question en cours.
  - Toute demande pour un autre appareil que le téléphone choisi est rejetée.
- **Alternatives considered**: laisser le bureau gérer (option B de Q1, rejetée) ; lancer
  `bluetoothctl` (dépendance à un outil externe, sortie à analyser, FR-007b).

## R2. Recherche des téléphones

- **Decision**: `Adapter1.SetDiscoveryFilter({"Transport": "bredr"})`, `StartDiscovery`, puis
  écoute de `ObjectManager.InterfacesAdded` et `Properties.PropertiesChanged` sous le chemin de
  l'adaptateur. La recherche dure au plus `--scan` (30 s par défaut). `StopDiscovery` et
  `SetDiscoveryFilter({})` sont toujours appelés en sortie, avec un contexte détaché borné à 3 s
  (`context.WithoutCancel`), même après Ctrl+C (FR-005, SC-005).
- **Filtre « téléphone »**: classe d'appareil majeure 0x02 (`(Class >> 8) & 0x1F == 2`), sinon
  `Icon == "phone"`. Les appareils sans classe ni icône sont « type inconnu » et listés après les
  téléphones ; les autres types sont exclus. Les appareils déjà appairés ne sont pas proposés (ils
  sont traités avant la recherche).
- **Affichage**: chaque nouveau téléphone est ajouté à la liste numérotée dès qu'il apparaît ;
  l'utilisateur peut taper un numéro à tout moment, ce qui arrête la recherche.
- **Rationale**: le transport BR/EDR exclut les appareils BLE (montres, balises), MAP n'existant
  qu'en BR/EDR. La classe est la donnée la plus fiable avant appairage.
- **Alternatives considered**: filtrer sur l'UUID MAP (souvent absent avant appairage, faute de
  SDP) ; attendre la fin de la recherche pour afficher (plus lent, contraire à FR-006).

## R3. Appairage, confiance, connexion, suppression

- **Decision**:
  - `Device1.Pair()` borné à 90 s (le temps de confirmer sur les deux écrans). Sur Ctrl+C ou
    délai : `Device1.CancelPairing()`. Si le `Pair` échoue, l'appareil n'est pas `Paired` : rien ne
    reste (FR-008). Si `Paired` est vrai mais l'étape suivante échoue, l'appairage est complet,
    pas partiel.
  - Après `Pair`, attendre `ServicesResolved` (10 s au plus) avant de lire `UUIDs`.
  - Confiance : `Properties.Set(Device1, "Trusted", true)`.
  - Connexion : `Device1.Connect()`. Un échec n'est pas bloquant (certains téléphones n'ont pas de
    profil à connexion automatique) : le test d'accès MAP ouvre sa propre connexion et reste la
    condition décisive.
  - Suppression (après confirmation, FR-010) : `Adapter1.RemoveDevice(path)`.
- **Rationale**: API BlueZ standard ; `CancelPairing` garantit l'absence d'appairage partiel.
- **Alternatives considered**: `ConnectProfile(MAP)` : MAP (client) est géré par obexd, pas par
  `Device1`.

## R4. Prérequis du PC

- **Decision**, dans l'ordre :
  1. Service Bluetooth : `NameHasOwner("org.bluez")` sur le bus système. Consigne :
     `sudo systemctl enable --now bluetooth`.
  2. obexd : `org.bluez.obex` présent ou activable sur le bus de session (`probeBuses` existant).
     Consigne : paquet selon la distribution (R5), puis `systemctl --user start obex`.
  3. Adaptateur : un `Adapter1` dans `GetManagedObjects` (premier par ordre de chemin, comme
     `bluetoothInfo`). Sinon : aucun adaptateur, fin (code 1).
  4. Allumé : `Powered`. Sinon, en interactif, `Properties.Set(Adapter1, "Powered", true)`. Si le
     blocage radio empêche l'allumage (erreur BlueZ `Blocked`/« rfkill », ou
     `/sys/class/rfkill/*/type == bluetooth` avec `soft` ou `hard` à 1) : consigne
     `rfkill unblock bluetooth` (blocage logiciel) ou interrupteur/touche (blocage matériel).
- **Rationale**: ne demande aucun droit particulier ; `sudo` n'est jamais lancé (FR-003).

## R5. Consigne obexd selon la distribution

- **Decision**: lire `ID` et `ID_LIKE` de os-release (mêmes fichiers que `probes.osRelease`) :
  - `debian`, `ubuntu` (et dérivées) : `sudo apt install bluez-obexd` ;
  - `fedora`, `rhel` : `sudo dnf install bluez-obexd` ;
  - `arch` : `sudo pacman -S bluez bluez-utils` (obexd est dans `bluez`) ;
  - `nixos` : `hardware.bluetooth.enable = true;` dans `configuration.nix` ;
  - autre : « installe le paquet obexd de ta distribution (souvent bluez-obexd) ».
- **Rationale**: reprend la table du README, seule source de vérité.

## R6. Confidentialité des appareils voisins

- **Decision**: la recherche et l'agent utilisent une connexion au bus système **sans** le traceur
  `--verbose` (`connOptions`), puisque `InterfacesAdded` contient les noms et adresses des voisins.
  En `--verbose`, seules des étapes sans nom sont écrites (« recherche : 3 téléphones »,
  « appairage de XX:XX:… » masqué). Rien n'est écrit dans la base ni le journal (FR-017, SC-004).
- **Rationale**: le traceur actuel écrit chaque message D-Bus ; il exposerait les voisins.

## R7. Boucle interactive, Ctrl+C et délais

- **Decision**: `prompter` existant (lecture ligne à ligne dans un goroutine) ; pendant la
  recherche, `select` sur les lignes tapées, les appareils trouvés, la fin de la recherche et
  `ctx.Done()`. Ctrl+C annule le contexte (fang `WithNotifySignal`) ; chaque nettoyage (arrêt de
  recherche, annulation d'appairage, retrait de l'agent) utilise un contexte détaché borné à 3 s.
  La commande porte l'annotation `stepTimeout` : `--timeout` borne chaque appel D-Bus, pas
  l'ensemble (les questions peuvent durer).
- **Rationale**: même mécanisme que `bsms compat` et les assistants du carnet.

## R8. Test d'accès aux messages

- **Decision**: même test que `bsms check` : `a.openSession` (verrou de transfert) puis `Folders`.
  En échec, consigne d'autorisation sur le téléphone (`compatAccessHint`, à partager) et
  proposition de réessayer après Entrée. Le premier accès déclenche la demande d'autorisation sur
  Android : la consigne le dit.
- **Rationale**: FR-011 ; aucune écriture, aucun envoi.

## R9. Sortie, JSON et codes de sortie

- **Decision**:
  - Interactif : questions et étapes sur stderr (`prompter`), résultat final sur stdout.
  - Sans terminal : aucune action (ni allumage, ni recherche, ni appairage, ni confiance, ni
    connexion) ; seules les lectures et le test d'accès (lecture seule) sont faits.
  - `--json` : `setupReport` (voir data-model) ; quand l'installation est incomplète, l'erreur
    porte le rapport (`setupError`, même principe que `deleteError`) pour que le JSON d'erreur
    contienne les conditions.
  - Codes : 0 complet ; 1 incomplet, abandon, démo, pas d'adaptateur ; 2 usage (`--scan` ≤ 0,
    argument).
- **Rationale**: cohérent avec les commandes existantes (principe V).

## R10. Service `bsms-serve`

- **Decision**: l'unité est « installée » si `bsms-serve.service` existe dans l'un de
  `/usr/lib/systemd/user`, `/etc/systemd/user`, `~/.config/systemd/user` (liste remplaçable dans
  les tests). En fin de succès : afficher `systemctl --user enable --now bsms-serve`, sans
  l'exécuter (Q2).
- **Rationale**: les paquets `.deb`/`.rpm` l'installent sous `/usr/lib/systemd/user`
  (`.goreleaser.yaml`) ; Homebrew non.

## R11. Testabilité

- **Decision**: interface optionnelle `btSetup`, implémentée par `dbusPhone` et par un faux dans
  les tests (comme `bluetoothInformer`) :
  `setupState`, `powerOn`, `discover`, `pair`, `trust`, `connect`, `remove`. L'agent est un
  ensemble de rappels (`pairPrompts`) fourni par la commande : le faux les appelle comme BlueZ le
  ferait. `simPhone` ne l'implémente pas (la démo est refusée avant).
- **Rationale**: principe IV ; toute la logique du parcours est testée sans Bluetooth. La partie
  D-Bus (`setup_bluez.go`) reste fine et est validée à la main (quickstart).
