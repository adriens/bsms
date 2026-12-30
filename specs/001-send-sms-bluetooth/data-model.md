# Data Model: bsms

Pas de persistance ; entités en mémoire pour une invocation.

## Device (téléphone compatible)

| Champ | Type | Règle |
|---|---|---|
| address | string | adresse MAC BlueZ ; clé d'identité ; tri croissant |
| name | string | alias BlueZ |
| connected | bool | état de connexion |

Compatible = appairé **et** annonce l'UUID MAP Server `00001132-0000-1000-8000-00805f9b34fb`.

Sélection : `--device` > `BSMS_DEVICE` > unique compatible ; 0 ou ≥ 2 sans choix explicite → erreur (code 1).

## Message

| Champ | Type | Règle |
|---|---|---|
| number | string | séparateurs ` .-()` retirés ; `^\+?[0-9]{3,15}$` ; local ou international, sans ajout d'indicatif |
| text | string | argument, ou entrée standard (`-`, ou texte omis avec pipe) ; UTF-8 valide, non vide (hors espaces), sans `END:MSG` ; LF/CRLF → CRLF, sauts de ligne finaux retirés |
| encoding | enum | `gsm7` \| `ucs2` (déduit du texte) |
| segments | int, 1 ≤ n ≤ 3 | 160/153 (gsm7) ou 70/67 (ucs2) ; 2–3 → avertissement ; > 3 → refus |

Toute violation → erreur d'usage (code 2) avant toute connexion Bluetooth.

## SendResult

| Valeur | Code de sortie | Sens |
|---|---|---|
| `accepted` | 0 | transfert `complete` : accepté par le téléphone, livraison non garantie |
| `refused` | 1 | transfert `error` |
| `unknown` | 3 | délai/interruption après début du push : vérifier avant de relancer |

Transitions du transfert : `queued` → `active` → `complete` \| `error` ; fin du délai avant état final → `unknown`.
