# Quickstart: valider la file d'attente

Contrats : [cli.md](./contracts/cli.md), [json-output.md](./contracts/json-output.md).
Modèle : [data-model.md](./data-model.md).

## Prérequis

- Go 1.27, go-task ; `task build` produit `bin/bsms`.
- Toujours une base jetable : `export BSMS_DB=$(mktemp -d)/bsms.db` (ne jamais toucher à la
  vraie base, constitution IV).

## 1. Tests automatiques (sans Bluetooth)

```sh
task lint test
```

Doivent couvrir, avec base temporaire et téléphone simulé :

| Scénario | Attendu |
|----------|---------|
| mise en file, téléphone simulé injoignable, passe | SMS `pending`, `attempts=1`, code 4 |
| A `low`, B `high`, C `urgent` puis passe | ordre d'envoi C, B, A (SC-003) |
| `urgent` ajouté pendant une passe (après le 1er envoi) | part en 2e position |
| TTL de 1 ms puis passe | `expired`, jamais envoyé (SC-002) |
| téléphone simulé « refusé » / « inconnu » | `rejected` code 1 / `unknown` code 3, jamais relancés |
| SMS `sending` orphelin + passe | passe à `unknown` |
| 3 passes concurrentes sur 100 SMS (goroutines, même base) | 100 `sent`, 0 doublon (SC-004) |
| 2 détenteurs du verrou de transfert | jamais 2 sessions simultanées |
| `replay` d'un `unknown` / d'un `sent` | nouveau `pending` lié / code 1 |
| `dlq` | une ligne par SMS + totaux ; `--json` valide |
| purge avec `BSMS_RETENTION=1ns` | finals supprimés, `pending` conservés |
| droits | dossier `0700`, base `0600` |
| `--watch --json` | chaque ligne est un JSON valide, sans numéro ni texte |

## 2. Contrôles manuels sans téléphone

```sh
export BSMS_DB=$(mktemp -d)/bsms.db
time bin/bsms send --queue +687000001 "test"          # < 1 s, #1 en file
bin/bsms send --queue --priority urgent +687000001 "alerte"   # rappel urgent sur stderr
bin/bsms send --ttl 1h +687000001 "x"; echo $?        # 2
bin/bsms queue list
bin/bsms queue priority 1 high && bin/bsms queue cancel 1
bin/bsms --device 00:00:00:00:00:00 queue poll; echo $?   # 4, #2 tentatives 1
bin/bsms queue dlq --json | jq .
stat -c '%a %n' "$(dirname "$BSMS_DB")" "$BSMS_DB"   # 700, 600
```

## 3. Validation réelle (manuelle, avec accord explicite de l'utilisateur)

Numéro de test fourni par l'utilisateur au moment du test, jamais écrit dans le dépôt.

```sh
export BSMS_DB=$(mktemp -d)/bsms.db NUM=…            # numéro donné par l'utilisateur
bin/bsms send --queue "$NUM" "bsms : test file low"
bin/bsms send --queue --priority urgent "$NUM" "bsms : test file urgent"
bin/bsms queue poll                                   # urgent reçu avant low, code 0
bin/bsms queue poll --watch &                         # Bluetooth coupé puis rallumé :
bin/bsms send --queue "$NUM" "bsms : test continu"    # part < 1 min après retour (SC-006)
```
