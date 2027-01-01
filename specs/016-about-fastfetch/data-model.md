# Data Model: `bsms about` façon fastfetch (016)

Aucune table ni migration : `bsms about` lit seulement l'état existant (R2). Les structures
ci-dessous existent en mémoire le temps d'une commande, et forment le JSON de
[contracts/cli.md](./contracts/cli.md).

## Snapshot (instantané)

Tous les champs actuels de `buildInfo` (`name`, `version`, `commit`, `date`, `revision`,
`commit_time`, `modified`, `built_by`, `go`, `compiler`, `os`, `arch`, `repository`,
`homebrew`, `docker`, `masked`) restent à la racine, inchangés (R10). S'y ajoutent :

| Champ | Type | Règle |
|---|---|---|
| `license` | texte | identifiant SPDX, `AGPL-3.0-only` ; propre à `about` (`bsms version --json` inchangé) |
| `interfaces` | liste de textes | `cli`, `tui`, `api`, `web`, dans cet ordre ; propre à `about` |
| `system` | Part System | toujours présent |
| `bluetooth` | Part Bluetooth | toujours présent |
| `obex` | Part Obex | toujours présent |
| `dbus` | Part DBus | toujours présent |
| `phone` | Part Phone | toujours présent |
| `database` | Part Database | toujours présent |
| `queue` | Part Queue | toujours présent |
| `inbox` | Part Inbox | toujours présent |
| `serve` | Part Serve | toujours présent |
| `journal` | Part Journal | toujours présent |

**Part (commun)** : chaque partie a `available` (booléen). Si `available` est faux, elle porte
`reason` : une raison française courte, qui sert aussi de conseil à l'affichage (FR-005). Dans
ce cas, elle n'a aucun autre champ. Valeurs de `reason` :
- « délai dépassé » ;
- « pas encore de base » ;
- « Bluetooth indisponible : le service bluetooth tourne-t-il ? » ;
- « aucun téléphone appairé : voir bsms devices » ;
- etc.

Un champ inconnu dans une partie disponible est omis, jamais inventé.

### System

| Champ | Type | Source (R5) |
|---|---|---|
| `user` | string | utilisateur courant |
| `host` | string | nom de la machine |
| `distro` | string, facultatif | `PRETTY_NAME` d'os-release |
| `kernel` | string | `uname` release |

Reste disponible même sans distribution (cas limite « système sans information de distribution »).

### Bluetooth

| Champ | Type | Règle (R3, R4) |
|---|---|---|
| `stack` | string | « BlueZ » |
| `version` | string, facultatif | `bluetoothd --version` |
| `adapter` | string, facultatif | nom de l'adaptateur |
| `powered` | bool | adaptateur allumé |

Indisponible si le bus système ou BlueZ ne répondent pas, ou s'il n'y a aucun adaptateur.

### Obex

| Champ | Type | Règle (R4b) |
|---|---|---|
| `running` | bool | `org.bluez.obex` a un propriétaire sur le bus de session |
| `activatable` | bool | le nom est démarrable à la demande |

Indisponible si le bus de session ne répond pas. Si `running` et `activatable` sont faux, la
partie reste disponible et l'affichage donne le conseil d'installation.

### DBus

| Champ | Type | Règle (R4b) |
|---|---|---|
| `system_bus` | bool | le bus système répond |
| `session_bus` | bool | le bus de session répond |
| `daemon` | string, facultatif | `dbus-daemon` ou `dbus-broker` (`/proc/<pid>/comm`) |
| `version` | string, facultatif | `<démon> --version` |
| `godbus` | string, facultatif | version du module godbus compilé dans bsms |

Toujours disponible : les deux bus absents se lisent dans `system_bus`/`session_bus`.

### Phone

| Champ | Type | Règle (R3) |
|---|---|---|
| `name` | string | alias BlueZ |
| `address` | string | adresse MAC |
| `connected` | bool | propriété `Connected` en cache |
| `battery` | int 0–100, facultatif | `Battery1.Percentage`, seulement s'il existe |
| `others` | int ≥ 0 | autres appareils compatibles appairés |
| `selected_by` | `device` \| `only` | `--device`/`BSMS_DEVICE`, ou unique appareil compatible |

Indisponible si la partie Bluetooth l'est, s'il n'y a aucun appareil compatible, ou si plusieurs
le sont sans `--device`. Dans ce dernier cas, la raison donne leur nombre.

### Database

| Champ | Type | Règle (R2) |
|---|---|---|
| `path` | string | chemin absolu (JSON) ; `~/…` à l'affichage (R11) |
| `size` | int | octets : fichier plus `-wal` |
| `schema` | int | `schema_version.version` |
| `current` | bool | `schema == len(migrations)` |
| `demo` | bool | réglage `demo` (011) |

Indisponible avec la raison « pas encore de base » si le fichier n'existe pas. Aucun fichier n'est
alors créé (US2 §1).

### Queue

| Champ | Type | Règle |
|---|---|---|
| `name` | string | file de la base (`default`) |
| `pending` | int | états `pending` et `sending` |
| `dlq` | int | états de `dlqStates` : `rejected`, `unknown`, `expired` |

### Inbox

| Champ | Type | Règle |
|---|---|---|
| `enabled` | bool | réglage `inbox.enabled` |
| `interval` | string, facultatif | réglage `inbox.interval` si activé (défaut 60s) |
| `total` | int | lignes de `inbox` |
| `unread` | int | `read_at IS NULL` |

Avec une base antérieure à 013 (pas de table `inbox`) : `total` et `unread` valent 0, et la
relève est désactivée.

### Serve

| Champ | Type | Règle (R6) |
|---|---|---|
| `running` | bool | verrou de `serve` effectivement tenu |
| `port` | int, facultatif | si `running` |
| `since` | horodatage, facultatif | dernier événement `started` (en marche) ou `stopped` (arrêté) |

### Journal

| Champ | Type | Règle |
|---|---|---|
| `events` | int | lignes de `event` |
| `last_seq` | int, facultatif | plus grand `seq` |
| `last_event` | string, facultatif | nom du dernier événement (catalogue 015) |
| `last_at` | horodatage, facultatif | date du dernier événement |

Avec une base antérieure à 015 : `events` vaut 0, sans les autres champs.

## Invariants

- Aucune partie ne contient de numéro, de texte de SMS ni de nom de contact (FR-011). Les requêtes
  ne lisent que des comptes, des états, des réglages et des dates.
- `database`, `queue`, `inbox`, `serve` et `journal` viennent du même passage en lecture seule.
  Ils sont tous indisponibles avec la même raison si la base est absente ou illisible.
- Masquage (`--mask`) : il ne change que l'affichage (R11). Le JSON est identique, sauf
  `masked: true`.
