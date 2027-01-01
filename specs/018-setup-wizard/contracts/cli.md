# Contract: `bsms setup`

## Synopsis

```text
bsms setup [--device ADRESSE] [--scan DURÉE] [--json] [--mask] [--verbose] [--timeout DURÉE]
```

| Option | Défaut | Effet |
|---|---|---|
| `--device` / `BSMS_DEVICE` | — | téléphone appairé à vérifier directement (pas de choix ni de recherche) ; doit être appairé, sinon erreur d'usage (code 2) |
| `--scan` | `30s` | durée maximale d'une recherche ; ≤ 0 : erreur d'usage (code 2) |
| `--json` | non | rapport JSON sur stdout (voir data-model `setupReport`) |
| `--timeout` | `30s` | borne chaque appel au Bluetooth (annotation `stepTimeout`), pas les questions |

Aucun argument positionnel (code 2 sinon).

## Modes

- **Interactif** (stdin et stderr sont des terminaux) : questions et étapes sur stderr, résumé
  final sur stdout. Peut allumer l'adaptateur, rechercher, appairer, marquer de confiance,
  connecter, supprimer un appairage (après confirmation).
- **Non interactif** : aucune question ni modification ; lecture de l'état et test d'accès (lecture
  seule) ; rapport sur stdout.

## Sortie texte (exemple fictif, succès)

```text
✓ Service Bluetooth
✓ Service de transfert (obexd)
✓ Adaptateur hci0
✓ Adaptateur allumé
✓ Téléphone : Téléphone de test (AA:BB:CC:DD:EE:FF)
✓ Accès aux messages annoncé
✓ Appareil de confiance
✓ Connecté
✓ Accès aux messages (dossiers : inbox, outbox, sent)

Installation terminée. Essaie :
  bsms send +687000001 "Bonjour"
  bsms inbox
Pour lancer bsms en arrière-plan (API locale, file traitée en continu) :
  systemctl --user enable --now bsms-serve
```

## Sortie texte (incomplète, sans terminal)

```text
✓ Service Bluetooth
✗ Service de transfert (obexd) : sudo apt install bluez-obexd, puis systemctl --user start obex
· Adaptateur (non vérifié)
…
```

Puis sur stderr : `bsms: installation incomplète : Service de transfert (obexd)` ; code 1.

## Codes de sortie

| Code | Cas |
|---|---|
| 0 | toutes les conditions `ok` (ou `warn` pour la connexion) |
| 1 | condition manquante, abandon (n, Ctrl+C, fin d'entrée), aucun adaptateur, base ou téléphone de démo |
| 2 | erreur d'usage (`--scan` invalide, argument, `--device` non appairé) |

## Garanties

- Aucun SMS envoyé, aucun message lu ou modifié, aucune écriture dans la base ni le journal.
- Jamais de `sudo` ni d'installation de paquet.
- Recherche toujours arrêtée et agent toujours retiré en sortie.
- Identique sous tout bureau ou sans bureau.
- Noms et adresses des voisins seulement à l'écran pendant le choix.
