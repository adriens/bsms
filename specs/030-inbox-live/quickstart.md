# Quickstart: SMS reçus en direct

Avec une base de démonstration et un `HOME` isolé (ne jamais toucher la vraie base) :

```bash
export HOME=$(mktemp -d) BSMS_DB=$HOME/bsms.db
bsms config set inbox.enabled true
bsms config set inbox.file ~/in/inbox.jsonl      # enregistré en /…/in/inbox.jsonl
bsms config set inbox.file relatif.jsonl          # code 2
```

1. **Suivi** : terminal A `bsms inbox list --follow` → avertissement « aucune relève en cours »,
   puis attente. Terminal B `bsms inbox fetch --watch` (téléphone simulé) → chaque nouveau SMS
   apparaît en A en moins de 2 s. Relancer A : plus d'avertissement.
2. **JSON** : `bsms inbox list --follow --json | jq .text`.
3. **Incompatibilité** : `bsms inbox list --follow --until 2027-01-01` → code 2.
4. **Fichier** : après une relève de 2 SMS nouveaux, `wc -l ~/in/inbox.jsonl` = 2,
   `stat -c %a` = 600, `jq . ~/in/inbox.jsonl` sans erreur ; relancer la relève : toujours 2.
5. **Échec** : `chmod 000 ~/in/inbox.jsonl`, nouveau SMS → avertissement, événement
   `inbox_file_failed` dans `bsms events`, SMS présent dans `bsms inbox list`.
6. **Rotation** : `: > ~/in/inbox.jsonl` puis nouveau SMS → 1 ligne.

Les tests automatiques couvrent ces scénarios (`go test -run 'Follow|InboxFile' .`).
