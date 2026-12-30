# bsms

Envoie des SMS depuis Linux via un téléphone Android appairé en **Bluetooth** :
ni câble, ni Wi-Fi, ni cloud. Les SMS partent avec la SIM du téléphone.

    bsms → D-Bus → obexd (BlueZ) → Bluetooth MAP → téléphone → SMS

**Linux uniquement** (toute distribution : binaire statique) : bsms s'appuie sur
BlueZ et obexd, absents de macOS, Windows et WSL.

## Installation

Archives pour Linux amd64, arm64 et armv7 dans les
[releases GitHub](https://github.com/adriens/bsms/releases) (avec
`checksums.txt`). Les releases sont **immuables** : une version publiée n'est
jamais modifiée ; une correction donne une nouvelle version.

Depuis les sources (Go et [go-task](https://taskfile.dev)) :

```bash
task install        # ou : task build → bin/bsms
```

## Appairer le téléphone

### 1. Installer BlueZ et obexd

| Distribution | Commande |
|---|---|
| Debian, Ubuntu | `sudo apt install bluez bluez-obexd` |
| Fedora | `sudo dnf install bluez bluez-obexd` |
| Arch | `sudo pacman -S bluez bluez-utils` (obexd est dans `bluez`) |
| NixOS | `hardware.bluetooth.enable = true;` dans `configuration.nix` |

Puis `sudo systemctl enable --now bluetooth`. Le service utilisateur `obex`
démarre à la demande ; `systemctl --user status obex` permet de le vérifier.

### 2. Appairer avec `bluetoothctl`

Téléphone visible (Réglages → Bluetooth ouvert), puis :

```text
$ bluetoothctl
[bluetooth]# power on
[bluetooth]# agent on
[bluetooth]# default-agent
[bluetooth]# scan on
            ... repérer la ligne « Device AA:BB:CC:DD:EE:FF NomDuTéléphone »
[bluetooth]# scan off
[bluetooth]# pair AA:BB:CC:DD:EE:FF      # confirmer le même code sur les deux écrans
[bluetooth]# trust AA:BB:CC:DD:EE:FF
[bluetooth]# connect AA:BB:CC:DD:EE:FF
[bluetooth]# quit
```

### 3. Autoriser l'accès aux messages (Android)

Réglages → Bluetooth → ⚙ à côté du PC → activer **Accès aux messages** (selon
les marques : « Partage des SMS », « Accès aux messages SIM »…). Au premier
`bsms check`, accepter la demande qui s'affiche sur le téléphone.

### 4. Vérifier

```bash
bsms devices   # AA:BB:CC:DD:EE:FF  NomDuTéléphone  connecté
bsms check     # AA:BB:CC:DD:EE:FF : accès aux messages OK (dossiers : inbox, outbox, …)
```

### Dépannage

- Téléphone absent de `bsms devices` : il n'annonce pas l'accès aux messages
  (MAP). Activer l'option ci-dessus, puis `remove AA:BB:CC:DD:EE:FF` dans
  `bluetoothctl` et réappairer.
- `bsms check` en échec : autorisation refusée sur le téléphone, téléphone hors
  de portée ou obexd arrêté (`systemctl --user status obex`).
- Détails : `bsms check --verbose` (étapes et trace D-Bus) et
  `journalctl --user -u obex -f`.

## Utilisation

```bash
bsms devices                              # téléphones compatibles
bsms check                                # teste l'accès, sans rien envoyer
bsms send +687XXXXXX "hello"              # numéro local ou international
bsms send --dry-run +687XXXXXX "test"     # affiche le bMessage, sans l'envoyer
uptime | bsms send +687XXXXXX             # texte lu sur l'entrée standard
bsms send +687XXXXXX - < message.txt      # « - » : entrée standard
bsms send +687XXXXXX -- "-1 °C ce matin"  # « -- » termine les options
```

- Options à n'importe quelle position. Plusieurs téléphones : `--device MAC` ou
  variable `BSMS_DEVICE`. Délai maximal : `--timeout` (30s par défaut).
- Un texte de 2 ou 3 SMS est envoyé avec un avertissement ; au-delà de 3 SMS,
  il est refusé (code 2).
- `--json` : un objet JSON sur stdout, erreurs comprises (ex.
  `{"result":"accepted","device":"…","number":"+687XXXXXX","encoding":"gsm7","segments":1}`).
- `--verbose` : étapes et trace D-Bus sur stderr.
- `--version`, `bsms help`, `bsms completion bash|zsh|fish|powershell|nushell`.
- Couleurs uniquement sur un terminal ; désactivées par `NO_COLOR=1`.

## Codes de sortie

| Code | Sens |
|---|---|
| 0 | Succès (`send` : message accepté par le téléphone, pas forcément livré) |
| 1 | Échec (aucun téléphone, refus, BlueZ…) |
| 2 | Erreur d'usage (option, numéro ou texte invalide, texte trop long) |
| 3 | Résultat inconnu : vérifier sur le téléphone avant de relancer, pour éviter un doublon |

## Développement

```bash
task                     # lint, tests, build
task release:check       # valide .goreleaser.yaml
task release:snapshot    # archives locales dans dist/, sans publier
```

Publier une version : `git tag v0.2.0 && git push origin v0.2.0` ; le workflow
`release` lance les tests puis GoReleaser.
