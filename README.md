# bsms

Envoie des SMS depuis Linux via un téléphone Android appairé en **Bluetooth** :
ni câble, ni Wi-Fi, ni cloud. Les SMS partent avec la SIM du téléphone.

    bsms → D-Bus → obexd (BlueZ) → Bluetooth MAP → téléphone → SMS

## Prérequis

- Linux avec `bluez` et `bluez-obexd`
- Téléphone appairé (`bluetoothctl`), avec l'**accès aux messages** autorisé
  pour ce PC dans ses réglages Bluetooth

## Utilisation

```bash
go install .

bsms devices                          # téléphones compatibles
bsms check                            # teste l'accès, sans rien envoyer
bsms send --dry-run +687XXXXXX "test" # affiche le message, sans l'envoyer
bsms send +687XXXXXX "hello"
echo "hello" | bsms send +687XXXXXX -
```

Les options se placent avant le numéro. S'il y a plusieurs téléphones :
`--device MAC` ou `BSMS_DEVICE`. Délai maximal : `--timeout` (30s par défaut).

## Codes de sortie

| Code | Sens |
|---|---|
| 0 | Message accepté par le téléphone (pas forcément livré) |
| 1 | Échec |
| 2 | Erreur d'usage |
| 3 | Résultat inconnu : vérifier sur le téléphone avant de relancer, pour éviter un doublon |

## Débogage

```bash
journalctl --user -u obex -f
```
