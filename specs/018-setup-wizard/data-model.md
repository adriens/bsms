# Data Model: Assistant d'installation (`bsms setup`)

Rien n'est stocké : toutes ces structures n'existent que le temps de la commande.

## setupCondition

Une étape vérifiable, dans l'ordre fixe ci-dessous.

| Champ | Type | Règle |
|---|---|---|
| `id` | string | `bluetooth`, `obex`, `adapter`, `powered`, `phone`, `map`, `trusted`, `connected`, `access` |
| `title` | string | libellé français (« Service Bluetooth », « Accès aux messages »…) |
| `result` | string | `ok`, `missing`, `unchecked` (après la première `missing`), `warn` (seulement `connected`, non bloquant) |
| `hint` | string | consigne si `missing` ou `warn` ; vide sinon |

Ordre et action automatique (interactif seulement) :

| id | Vérification | Action si manquante |
|---|---|---|
| `bluetooth` | `org.bluez` présent sur le bus système | consigne `sudo systemctl enable --now bluetooth` |
| `obex` | `org.bluez.obex` présent ou activable | consigne paquet selon distribution (R5) |
| `adapter` | un adaptateur | fin (rien à proposer) |
| `powered` | adaptateur allumé | allumage ; si bloqué, consigne rfkill |
| `phone` | un téléphone retenu (appairé) | choix parmi les appairés ou recherche + appairage |
| `map` | le téléphone annonce l'accès aux messages | consigne réglage + proposition de supprimer et réappairer |
| `trusted` | de confiance | marquer de confiance |
| `connected` | connecté | connexion ; échec = `warn`, on continue |
| `access` | session MAP + liste des dossiers | consigne d'autorisation, réessai |

## setupState (lu auprès de BlueZ)

| Champ | Type |
|---|---|
| `Bluetooth` | bool (service présent) |
| `Obex` | bool (présent ou activable) |
| `Adapter` | string (ex. `hci0`, vide si aucun) |
| `Powered` | bool |
| `Blocked` | `""`, `soft`, `hard` (rfkill) |
| `Paired` | []pairedDevice |

`pairedDevice` : `Address`, `Name`, `Phone` (classe/icône téléphone), `MAP` (UUID MAP annoncé),
`Trusted`, `Connected`.

## nearbyDevice (recherche)

| Champ | Type | Règle |
|---|---|---|
| `Address` | string | affichée via `display.mac` (mode masqué) |
| `Name` | string | « (sans nom) » si vide ; jamais journalisé (FR-017) |
| `Kind` | `phone` / `unknown` | les autres types sont exclus |

Ordre : téléphones dans l'ordre d'apparition, puis « type inconnu ». Un numéro attribué ne change
plus.

## pairPrompts (rappels de l'agent)

| Rappel | Usage |
|---|---|
| `confirm(passkey uint32) bool` | code sur 6 chiffres, réponse o/oui |
| `display(code string)` | code à saisir sur le téléphone |
| `ask() (string, bool)` | code affiché par le téléphone |

Tous reçoivent le contexte : Ctrl+C ou `Cancel` de BlueZ interrompent la question.

## setupReport (sortie)

```json
{
  "complete": false,
  "device": "AA:BB:CC:DD:EE:FF",
  "folders": ["inbox", "outbox", "sent"],
  "conditions": [
    {"id": "bluetooth", "title": "Service Bluetooth", "result": "ok"},
    {"id": "access", "title": "Accès aux messages", "result": "missing",
     "hint": "sur le téléphone, autorise l'accès aux messages pour cet ordinateur (…)"}
  ],
  "next": ["bsms send", "bsms inbox", "systemctl --user enable --now bsms-serve"]
}
```

- `device` : adresse du téléphone retenu (masquée en mode masqué), absente si aucun.
- `folders` : seulement si `access` est `ok`.
- `next` : seulement si `complete` ; la commande `bsms-serve` seulement si l'unité est installée ;
  `BSMS_DEVICE=<adresse>` ajouté s'il y a plusieurs téléphones compatibles.

## Transitions

```text
prérequis PC ──ok──▶ choix/appairage ──▶ map ──▶ confiance ──▶ connexion ──▶ accès ──▶ succès
     │                    │               │                                   │
  missing ◀── Entrée ─────┴───────────────┴──── revérifier ◀──────────────────┘
     │
  abandon (n, Ctrl+C, fin d'entrée) ──▶ code 1
```
