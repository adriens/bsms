# Data Model: `bsms compat`

Aucune table ni migration : tout est en mémoire, le temps de la commande.

## compatReport

| Champ (JSON) | Type | Règles |
|---|---|---|
| `checks` | `[]compatCheck` | toujours 3 éléments, dans l'ordre `devices`, `check`, `inbox` |
| `facts` | `compatFacts` | informations relevées (R1–R3) |
| `answers` | `compatAnswers` | réponses ou options |
| `link` | string | URL pré-remplie, ≤ 8 000 caractères (R7) |

## compatCheck

| Champ | Type | Règles |
|---|---|---|
| `name` | string | `devices` \| `check` \| `inbox` |
| `result` | string | `ok` \| `failed` \| `untested` ; affiché « OK », « Échec », « Non testé » |
| `reason` | string, omis si vide | seulement si `failed` ; sans adresse Bluetooth, numéro ni texte (R4) |
| `count` | int, omis | `inbox` en `ok` seulement : nombre d'entrées listées (≤ 100) |
| `more` | bool, omis | `inbox` : le plafond de 100 est atteint |

Transitions : `untested` par défaut, puis `ok` ou `failed`. `check` et `inbox` restent
`untested` si la vérification précédente n'est pas `ok`.

## compatFacts

| Champ | Type | Règles |
|---|---|---|
| `vendor_id` | string, omis | `0x%04X`, source `bluetooth:` seulement (R2) |
| `brand` | string, omis | déduite de la table R2 |
| `device_type` | string, omis | R3 |
| `profiles` | `[]string` | profils nommés (R3), ordre stable ; `+N autres` en dernier |
| `folders` | `[]string` | dossiers de `Folders` si `check` est `ok` |
| `battery` | int, omis | 0–100, omis si inconnu |
| `bsms` | string | version de bsms |
| `bluez` | string, omis | version de BlueZ |
| `distro` | string, omis | PRETTY_NAME |
| `desktop` | string, omis | `XDG_CURRENT_DESKTOP`, sinon `DESKTOP_SESSION` |

Aucun de ces champs ne contient l'adresse, le nom Bluetooth, un numéro, un texte, le nom
d'utilisateur ou celui de la machine (FR-006).

## compatAnswers

| Champ | Type | Règles |
|---|---|---|
| `brand` | string | `--brand`, question, ou `facts.brand` ; ≤ 80 caractères, sans caractère de contrôle |
| `model` | string | `--model` ou question (défaut : nom Bluetooth) ; mêmes règles |
| `android` | string | `--android` ou question ; mêmes règles |

## Correspondance avec le formulaire (R7)

| Id du formulaire | Source |
|---|---|
| `marque` | `answers.brand` |
| `modele` | `answers.model` |
| `android` | `answers.android` |
| `distribution` | `facts.distro` |
| `bureau` | `facts.desktop` |
| `bluez` | `facts.bluez` |
| `bsms` | `facts.bsms` |
| `devices` | `Oui` si `checks[devices]` est `ok`, sinon `Non` |
| `check` | `OK`, `Échec` ou `Non testé` |
| `details` | raisons des échecs, une par ligne |
| `rapport` | `facts` (constructeur, type, profils, dossiers, batterie) et réception |
| `envoi`, `reglage` | jamais remplis |
