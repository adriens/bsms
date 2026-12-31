# Contract: CLI du mode démo

## `bsms demo`

```text
bsms demo [--port N] [--pace calme|normal|charge] [--no-history] [--no-traffic] [--reset]
          [--console] [--json]
```

| Option | Défaut | Effet |
|--------|--------|-------|
| `--port N` | `8090` | port d'écoute sur 127.0.0.1 et [::1] (0 : port libre au hasard) |
| `--pace` | `normal` | rythme du trafic : `calme` ≈ 3, `normal` ≈ 10, `charge` ≈ 40 SMS/min (`chargé` accepté) |
| `--no-history` | non | n'ajoute pas l'historique de 7 jours à une base neuve |
| `--no-traffic` | non | aucun SMS généré : seuls l'historique et les SMS soumis par l'utilisateur |
| `--reset` | non | remplace la base de démo par une base neuve avant de démarrer |
| `--console` | non | ouvre la console plein écran au lieu du journal ; quitter la console arrête la démo |
| `--json` | non | journal en JSON Lines sur stdout, chaque objet avec `"simulation": true` |

Ignorés : `BSMS_DB` (la démo n'utilise que `~/.config/bsms/demo/`), `--device`, `BSMS_DEVICE`.
`--verbose` n'affiche aucune trace D-Bus (aucun D-Bus n'est ouvert). `--console` et `--json`
ensemble : erreur d'usage.

Sortie au démarrage (stderr, texte) :

```text
SIMULATION : aucun SMS ne sera envoyé
démo · base : ~/.config/bsms/demo/bsms.db
démo · accueil : http://127.0.0.1:8090/  (et http://[::1]:8090/)
démo · tableau de bord : http://127.0.0.1:8090/dashboard
démo · identifiants : demo / demo
démo · trafic : normal (≈ 10 SMS/min) ; Ctrl-C pour arrêter
```

Puis une ligne par événement et par requête, préfixée « démo · », sans numéro ni texte.

Codes de sortie :

| Code | Cas |
|------|-----|
| 0 | arrêt par Ctrl-C, SIGTERM ou sortie de la console |
| 1 | port occupé (« … choisissez un autre port avec --port »), démo déjà lancée sur la base, fichier existant qui n'est pas une base de démo, `--reset` pendant une démo |
| 2 | usage (option inconnue, rythme inconnu, port hors 0–65535, `--console` hors terminal ou avec `--json`) |

## `bsms console --demo`

Ouvre la console sur la base de démo au lieu de `BSMS_DB`. Bandeau « SIMULATION » dans l'en-tête.
Les passes lancées depuis cette console utilisent le téléphone simulé. Base absente : code 1,
« aucune base de démo : lancez d'abord bsms demo ». Même chose pour `bsms contact console --demo`.

## Toute console sur une base de démo

Même ouverte par `BSMS_DB=~/.config/bsms/demo/bsms.db bsms console`, la console affiche le
bandeau « SIMULATION » et utilise le téléphone simulé.

## Commandes d'envoi sur une base de démo

`bsms send`, `bsms queue poll` et toute commande qui lance une passe, avec `BSMS_DB` pointant vers
une base de démo : code 1,

```text
erreur : base de démo : aucun envoi réel depuis cette base (bsms demo)
```

La mise en file seule (`bsms send --queue --no-poll`) reste permise : elle n'envoie rien, et la
démo traitera le SMS. Les commandes de consultation (`queue list`, `queue show`, `contact list`…)
fonctionnent normalement.
