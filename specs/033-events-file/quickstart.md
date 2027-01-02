# Quickstart : valider `events.file`

HOME isolé : `export HOME=$(mktemp -d)`, binaire de dev.

1. `bsms config set events.file ~/ev.jsonl` puis `bsms send --no-poll +687000001 "test"` :
   `~/ev.jsonl` contient une ligne `queued`, identique à `bsms events --json --limit 1`.
2. `bsms config set events.file ev.jsonl` → code 2. Même chemin qu'`inbox.file` → code 2.
3. `chmod 000 ~/ev.jsonl`, un autre `send --no-poll` : la commande réussit, avertissement sur
   stderr, `bsms events --name events_file_failed` en montre un. `chmod 600`, un troisième
   `send` : le fichier contient les trois `queued` et l'échec, dans l'ordre, une fois chacun.
4. `mv ~/ev.jsonl ~/ev.1`, un `send` : nouveau `~/ev.jsonl` avec ce seul événement.
5. `bsms about` : le fichier du journal est affiché. `bsms config set events.file ""` : plus
   rien n'est ajouté.

Les tests automatiques (`events_file_test.go`) couvrent aussi plusieurs processus, l'arrêt entre
écriture et commit, la conservation et le rattrapage de `serve`.
