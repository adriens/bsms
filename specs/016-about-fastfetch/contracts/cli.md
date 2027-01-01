# Contrat CLI : `bsms about` (016)

## Synopsis

```
bsms about [--json] [--mask] [--device <adresse>]
```

- La commande ne prend aucun argument, ni aucune nouvelle option.
- `--json`, `--mask` et `--device` sont les options globales existantes. `BSMS_DB`, `BSMS_DEVICE`
  et `BSMS_MASK` sont respectés.
- Code de sortie : **toujours 0** (FR-005). Seule une erreur d'usage, comme un argument en trop,
  donne 2.
- Effets de bord : aucun. La commande ne crée, ne migre et n'écrit aucune base ni aucun fichier.
  Elle ne contacte aucun téléphone, n'ouvre et ne joint aucun port, et ne démarre pas `serve`
  (FR-003, FR-004).
- `bsms version` est inchangé (FR-013).

## Sortie texte (terminal de 60 colonnes ou plus)

Illustration, avec des données fictives, sur 80 colonnes et sans couleur :

```
       ██▄         adriens@pc
       ████▄       ──────────
    ▄  ██ ▀██▄     bsms       v0.20.0 · a1b2c3d · go1.27.5 · linux/amd64
                   interfaces cli · tui (console) · api + web (serve)
    ▀██▄██ ▄██▀    système    Ubuntu 26.04.1 LTS · noyau 7.0.0-56-generic
      ▀████▀       bluetooth  BlueZ 5.85 · hci0 allumé
      ▄████▄       obex       obexd actif (bus de session)
    ▄██▀██ ▀██▄    d-bus      système ✓ · session ✓ · dbus-daemon 1.16.2
    ▀  ██ ▄██▀     godbus     v5.2.4
       ████▀       téléphone  Pixel de test · connecté · ▕████░▏╸ 76 %
       ██▀         base       2,1 Mo · schéma 6 · ~/.config/bsms/bsms.db
                   file       3 en attente · 0 en échec
  █▄▄ █▀ █▀▄▀█ █▀  reçus      12 · 2 non lus · relève toutes les 60s
  █▄█ ▄█ █ ▀ █ ▄█  service    en marche · 127.0.0.1:8080 · depuis 2 h
                   journal    2 149 événements · dernier : envoyé il y a 3 min
                   licence    AGPL-3.0-only · © adriens · sans garantie
                   liens      github.com/adriens/bsms
                              brew install --cask adriens/tap/bsms
                              docker pull rastadidi/bsms
                   ███ ███ ███ ███ ███
```

Le dessin final du logo est laissé à l'implémentation : environ 12 lignes, symbole ᛒ en bleu
Bluetooth, « bsms » en dégradé dessous (R8).

### Lignes

Elles s'affichent dans cet ordre (FR-002). Les clés sont en français, en minuscules, alignées :

| Clé | Valeur disponible | Valeur indisponible |
|---|---|---|
| en-tête | `utilisateur@machine`, souligné | `—@—` |
| `bsms` | version · commit · go · plateforme | (toujours disponible) |
| `interfaces` | `cli · tui (console) · api + web (serve)` (toujours, même masqué) | — |
| `système` | distribution · noyau `<release>` | `noyau <release>` seul, ou `—` |
| `bluetooth` | `BlueZ <ver>` · `<adaptateur>` allumé/éteint | `indisponible : le service bluetooth tourne-t-il ?` |
| `obex` | `obexd actif (bus de session)` ou `obexd démarrable à la demande` | `absent : installe bluez-obexd (envoi impossible)`, ou `pas de bus de session (SSH ?) : envoi impossible` |
| `d-bus` | `système ✓/✗ · session ✓/✗ · <démon> <ver>` | démon ou version omis s'ils sont inconnus |
| `godbus` | version du module (ex. `v5.2.4`) | `—` |
| `téléphone` | nom · connecté/déconnecté · batterie (si connue : jauge `▕████░▏╸` de 5 cases de 20 %, verte, jaune sous 50 %, rouge sous 20 %, puis `n %`) · `+n autres` | `aucun téléphone appairé : voir bsms devices`, ou `n téléphones compatibles : précise --device` |
| `base` | taille · `schéma n` · `démo` · `migrée au prochain usage` · `~/…` (en dernier : tronqué d'abord) | `pas encore de base` |
| `file` | `n en attente · m en échec` | `—` |
| `reçus` | `n · m non lus · relève toutes les <intervalle>` | relève désactivée : `relève désactivée (bsms config set inbox.enabled true)` |
| `service` | `en marche · 127.0.0.1:<port> · depuis <durée>`, ou `arrêté depuis <durée>`, ou `arrêté` | `—` |
| `journal` | `n événements · dernier : <libellé> il y a <durée>` | `aucun événement` |
| `licence` | `AGPL-3.0-only · © adriens · sans garantie` (toujours, même masqué) | — |
| `liens` | dépôt, brew, docker (une ligne chacun) | — |
| palette | blocs de couleur | omise sans couleur |

Avec `--mask` : l'en-tête devient `•••@•••`, le nom du téléphone devient `téléphone masqué`, et la
ligne `affichage masqué (--mask / BSMS_MASK)` s'ajoute en fin de sortie, comme aujourd'hui.

### Largeur

- Chaque ligne tient dans la largeur du terminal, de 40 à 200 colonnes. Une valeur trop longue
  est tronquée avec « … ».
- Sous 60 colonnes, le logo compact (4 lignes) s'affiche d'abord, puis les lignes dessous.
- Hors terminal, la largeur vaut 80 colonnes.

### Couleur et animation

- **Terminal interactif** (et pas `TERM=dumb`) : l'animation joue pendant la collecte. Elle
  s'arrête dès que les informations sont prêtes (300 ms au moins, 1 s au plus), ou sur une
  touche. La présentation en couleur suit.
- **`NO_COLOR`, `TERM=dumb` ou hors terminal** : pas d'animation, pas de couleur, pas de palette,
  aucune séquence d'échappement.

## Sortie JSON (`--json`)

Un seul objet, sans animation. Les champs actuels restent à la racine, à l'identique. Le détail
des parties est dans [data-model.md](../data-model.md). Exemple fictif :

```json
{
  "name": "bsms", "version": "0.20.0", "go": "go1.27.5", "compiler": "gc",
  "os": "linux", "arch": "amd64", "repository": "https://github.com/adriens/bsms",
  "homebrew": "adriens/tap/bsms", "docker": "rastadidi/bsms", "license": "AGPL-3.0-only",
  "interfaces": ["cli", "tui", "api", "web"],
  "system": {"available": true, "user": "test", "host": "pc", "distro": "Ubuntu 26.04.1 LTS", "kernel": "7.0.0-56-generic"},
  "bluetooth": {"available": true, "stack": "BlueZ", "version": "5.85", "adapter": "hci0", "powered": true},
  "obex": {"available": true, "running": true, "activatable": true},
  "dbus": {"available": true, "system_bus": true, "session_bus": true, "daemon": "dbus-daemon", "version": "1.16.2", "godbus": "v5.2.4"},
  "phone": {"available": true, "name": "Pixel de test", "address": "00:11:22:33:44:55", "connected": true, "battery": 76, "others": 0, "selected_by": "only"},
  "database": {"available": true, "path": "/home/test/.config/bsms/bsms.db", "size": 2202009, "schema": 6, "current": true, "demo": false},
  "queue": {"available": true, "name": "default", "pending": 3, "dlq": 0},
  "inbox": {"available": true, "enabled": true, "interval": "60s", "total": 12, "unread": 2},
  "serve": {"available": true, "running": true, "port": 8080, "since": "2027-01-01T11:20:56+11:00"},
  "journal": {"available": true, "events": 2149, "last_seq": 2149, "last_event": "sent", "last_at": "2027-01-01T13:17:09+11:00"}
}
```

Partie indisponible : `{"available": false, "reason": "pas encore de base"}`.

## Aide

- `Short` : « Présente bsms et son état : système, Bluetooth, téléphone, file, service ».
- `Long` :
  - liste les informations affichées ;
  - rappelle que rien n'est envoyé et que ni le téléphone ni le réseau ne sont contactés ;
  - précise que les informations indisponibles sont marquées « — » ou accompagnées d'un conseil ;
  - donne le comportement de `--mask` et de `--json`.
- Exemples : `bsms about`, `bsms about --json`, `bsms about --mask`, `bsms about | cat`.
