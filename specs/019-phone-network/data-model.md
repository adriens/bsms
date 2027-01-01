# Data Model: État réseau du téléphone

## NetworkState (JSON de la colonne `event.network`, de `about --json` et de l'API)

| Champ | Type | Règle |
|---|---|---|
| `service` | bool | réseau mobile présent |
| `signal` | int | 0 à 5 ; 0 si pas de service |
| `roaming` | bool | itinérance |
| `operator` | string, facultatif | nom court renvoyé par le téléphone ; caractères imprimables, 32 au plus ; vide → absent |
| `battery` | int, facultatif | 0 à 100 ; `Battery1` sinon `battchg` × 20 |
| `at` | instant | heure du relevé |

Jamais : état d'appel, numéro, nom ou adresse du téléphone.

## Événements (catalogue du journal, `eventNames`)

| Nom | Niveau | Libellé | Symbole | Quand | `cause` |
|---|---|---|---|---|---|
| `network_state` | info | état du réseau | ◉ | premier relevé réussi après démarrage de `serve` | — |
| `network_lost` | warn | réseau perdu | ⊗ | service 1 → 0 | — |
| `network_back` | info | réseau retrouvé | ↻ | service 0 → 1 | — |
| `network_changed` | info | réseau changé | ⇄ | opérateur, itinérance, signal stable | `opérateur`, `itinérance` ou `signal` |
| `battery_low` | warn | batterie faible | ▁ | batterie ≤ seuil, réarmé à seuil + 10 | — |
| `network_unavailable` | warn | réseau illisible | ⚠ | cause apparue ou changée | `reserved`, `refused`, `unreachable` |

Tous : source `serve` (ou `demo`), file de `serve`, `network` rempli sauf pour
`network_unavailable`.

## Migration 7

`ALTER TABLE event ADD COLUMN network TEXT` — JSON `NetworkState`, NULL pour les autres
événements. Aucune donnée existante modifiée.

## Réglages (`bsms config`)

| Clé | Défaut | Règle |
|---|---|---|
| `network.enabled` | `true` | relevé par `serve` |
| `network.interval` | `5m` | durée ≥ 1m |
| `network.battery_low` | `20` | entier de 5 à 50 (%) |

## État en mémoire de `serve` (`networkLoop`)

`last` (dernier état consigné), `signalCandidate`, `batteryLow` (armé/déclenché),
`unavailable` (cause courante), `next`, `lastRead`, `lastError` pour `/health`.

Transitions : voir research R6 et R7.

## AudioStack (`about`)

| Champ | Type | Règle |
|---|---|---|
| `server` | string | `PipeWire`, `PulseAudio` ou vide |
| `server_version` | string, facultatif | |
| `manager` | string, facultatif | `WirePlumber`, `pipewire-media-session` |
| `manager_version` | string, facultatif | |
| `handsfree` | string, facultatif | `free` ou `reserved`, d'après le dernier relevé |

## Condition `network` de `bsms setup`

Ajoutée après `access` ; résultats `ok` ou `warn` (jamais `missing`) ; n'entre pas dans le
calcul de `complete`.
