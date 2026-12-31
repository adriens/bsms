# Contract: `bsms send --queue`

## Options

| Option | Effet |
|--------|-------|
| `--queue` | met en file, puis lance une passe de traitement (toute la file, par priorité) |
| `--no-poll` | avec `--queue` : mise en file seule (comportement v0.5.0) ; sans `--queue` : erreur d'usage, code 2 |
| `--timeout` | chaque étape de la passe, et attente maximale du verrou de transfert |
| `--plain` | non ajouté à `send` : hors terminal, `TERM=dumb` ou `--json`, la sortie est brute |

## Codes de sortie (`--queue` sans `--no-poll`)

| Code | Cas |
|------|-----|
| 0 | file traitée, plus rien en attente |
| 4 | SMS encore en attente : téléphone injoignable, verrou occupé, passe interrompue |
| 1 | SMS rejeté par le téléphone, ou erreur (base, choix du téléphone…) |
| 3 | résultat inconnu |
| 2 | erreur d'usage (inchangé) |

Une erreur de mise en file garde ses codes actuels ; aucune passe n'a lieu.

## Sortie texte

stdout :

```text
en file #12 (file default, priorité low) pour michele (+687000001), échéance 2027-01-01 13:00
file default : 1 envoyé, 0 rejeté, 0 inconnu, 0 expiré, 0 en attente
```

(dans un terminal, la seconde ligne est le tableau récapitulatif de `queue poll`). stderr :
affichage animé dans un terminal. Code 4 :

```text
le SMS reste en file : il partira à la prochaine passe (bsms queue poll, ou le service)
bsms: 1 SMS encore en attente : <cause>
```

Le rappel « urgent » n'apparaît qu'avec `--no-poll`.

## Sortie JSON

Succès :

```json
{"queued": true, "sms": {"id": 12, "...": "..."}, "poll": {"queue": "default", "device": "AA:BB:CC:DD:EE:FF", "sent": 1, "rejected": 0, "unknown": 0, "expired": 0, "pending": 0}}
```

Groupe : `"group"` et `"sms": [...]` comme en v0.5.0, plus `"poll"`.

Erreur de passe (codes 1, 3, 4) :

```json
{"error": "1 SMS encore en attente : …", "code": 4, "queued": true, "sms": {"id": 12}, "poll": {"pending": 1}}
```

`--no-poll` : document v0.5.0 inchangé (pas de `poll`).
