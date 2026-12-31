# Quickstart: Envoi immédiat après mise en file

Prérequis : `go build -o /tmp/bsms .` ; base jetable `export XDG_DATA_HOME=$(mktemp -d)`.
Numéros fictifs uniquement (+687000001…).

## Tests automatisés

```sh
go test ./... -run 'TestSendQueue|TestQueuePoll'
```

Couvrent : passe après mise en file (téléphone simulé joignable → `sent`, code 0), injoignable
(`pending`, code 4), rejet (code 1), verrou tenu (retour en `--timeout`, code 4, aucun envoi),
JSON (`queued` + `poll`), `--no-poll` (sortie v0.5.0, aucun appel au téléphone), `--no-poll`
sans `--queue` (code 2).

## Scénarios manuels

1. Téléphone hors de portée :
   `/tmp/bsms send --queue --timeout 5s +687000001 "test"` → ligne « en file #1 », passe,
   `bsms: 1 SMS encore en attente…`, code 4 ; `bsms queue list` montre #1.
2. `/tmp/bsms send --queue --no-poll +687000001 "test"` → une seule ligne « en file #2 »,
   code 0, aucune tentative Bluetooth.
3. `/tmp/bsms send --no-poll +687000001 "test"` → code 2.
4. `/tmp/bsms --json send --queue --timeout 5s +687000001 "test" | jq .poll` → bilan.
5. Dans un pty (`script -qc "…" /dev/null`) : affichage animé puis tableau récapitulatif.
