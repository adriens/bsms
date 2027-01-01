# Contrat CLI : journal d'événements (015)

## `bsms events`

```text
bsms events [--since <durée|date>] [--until <date>] [--sms <id>] [--received <id>]
            [--level info|warn|error] [--name <événement>]… [--source <origine>]…
            [--limit <n>] [--follow] [--json]
```

- Sans `--follow` : les `--limit` (défaut 50) événements les plus récents correspondants, **du
  plus récent au plus ancien**. `--since` accepte une durée (`2h`, `3d`) ou une date, comme
  `inbox list`.
- `--level warn` : avertissements et erreurs (niveau minimal).
- `--sms 42` : événements dont le SMS concerné ou lié (`ref`) est #42 : mise en file → issue,
  rejeu (SC-006).
- `--follow` : affiche d'abord les `--limit` plus récents (ordre croissant), puis chaque nouvel
  événement consigné par n'importe quel processus, en moins de 2 s, par ordre de `seq`, jusqu'à
  Ctrl-C (code 0). Compatible avec les filtres ; `--until` interdit (erreur d'usage, code 2).
- Sortie lisible (une ligne par événement) :

  ```text
  01/01 09:12:00  INFO   cli      ✗ annulé                #12 high
  01/01 09:12:03  WARN   serve    ⚠ connexion impossible  #13 téléphone injoignable (délai dépassé) (nouvel essai dans 4s)
  ```

  Date courte (heure seule si aujourd'hui), niveau, origine (`reprise` pour `backfill`), icône
  et libellé du catalogue, SMS concerné (`#id` envoyé, `reçu #id` reçu), nombre ou cause.
- `--json` : sans `--follow`, un document `{"events": [...], "total": n}` (ordre décroissant) ;
  avec `--follow`, une ligne JSON par événement (JSON Lines), même forme que l'API.
- Codes : 0 ; 1 base illisible ; 2 option invalide. Aucun événement : message « aucun
  événement » (stdout), code 0.
- `--mask` : aucun effet sur le contenu (aucune donnée personnelle), accepté.

## Commandes existantes : effets

| Commande | Événements consignés (origine `cli`) |
|----------|--------------------------------------|
| `send`, `send --file` | `enqueued` par SMS ; puis ceux de la passe (`sent`, `rejected`, …) |
| `queue poll [--watch]` | ceux de la passe ; `started`/`stopped` avec `--watch` |
| `queue cancel` / `priority` / `replay` | `cancelled` / `priority_changed` / `replayed` + `enqueued` |
| `queue delete` / `queue purge` | `deleted` par SMS / `queue_purged` |
| `inbox fetch` | `sms_received` par SMS, `inbox_fetched`, `inbox_failed`, `inbox_unread_restored` |
| `inbox stop` | `opt_out_applied` (si un contact change) |
| `inbox purge` | `inbox_purged` |
| toute commande qui ouvre la base | `history_pruned` si la conservation a effacé quelque chose |

L'affichage en direct de `send` et `queue poll` montre les événements **après** leur
consignation (mêmes libellés, icônes et niveaux), sans changement visible par rapport à
aujourd'hui.

## `bsms serve`

- Son journal (terminal, logfmt, `--json`) est alimenté **uniquement** par le journal
  d'événements, à partir du dernier `seq` présent à son démarrage : il montre aussi les
  événements des autres processus (ex. `annulé #12 (cli)`), chacun une fois.
- Le format texte ajoute l'origine quand elle n'est pas `serve` : `annulé #12 (cli)`.
- `--json` : mêmes lignes qu'aujourd'hui, avec en plus `seq`, `source`, `level` (R12).
- Nettoyage horaire : `history_pruned` quand quelque chose a été effacé.

## Aide

`bsms events --help` liste les noms d'événements, leurs libellés et niveaux (généré depuis le
catalogue), et explique le curseur de l'API.
