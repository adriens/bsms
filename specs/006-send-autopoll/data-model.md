# Data Model: Envoi immédiat après mise en file

Pas de changement de schéma.

## SMS en file (table `sms`, inchangée)

Créé par `send --queue` à l'état `pending`, puis transformé par la passe selon le cycle
existant : `pending → sending → sent | failed (rejeté) | unknown`, `pending → expired`,
ou reste `pending` (connexion impossible, verrou occupé).

## passSummary (en mémoire, existant)

| Champ | Changement |
|-------|------------|
| `Queue`, `Device`, `Sent`, `Rejected`, `Unknown`, `Expired`, `Pending` | inchangés |
| `busy` (non exporté) | nouveau : vrai si le verrou n'a pas été obtenu dans `lockWait` ; `err()` → `n SMS encore en attente : un autre transfert Bluetooth est en cours` (`errPending`, code 4) |

## pass (en mémoire, existant)

| Champ | Changement |
|-------|------------|
| `lockWait time.Duration` | nouveau : 0 = attente illimitée (`queue poll`), > 0 = attente bornée (`send --queue`, = `--timeout`) |

## queuedPollError (en mémoire, nouveau)

Erreur de passe après une mise en file réussie : l'erreur d'origine (code de sortie), le
document de mise en file (`queued`, `sms`, `group`) et le `passSummary`, pour la sortie JSON
d'erreur ([contracts/cli.md](./contracts/cli.md)).
