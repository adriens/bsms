# Quickstart : valider `bsms about` façon fastfetch (016)

Toutes les étapes utilisent une base temporaire ou la démo. Rien n'est envoyé, et le téléphone
n'est jamais contacté. Le contrat de sortie est dans [contracts/cli.md](./contracts/cli.md), les
champs dans [data-model.md](./data-model.md).

## Préparation

```sh
go build -o /tmp/bsms016 .
export T=$(mktemp -d)
export HOME=$T GOMODCACHE=$(go env GOMODCACHE)   # pas de base réelle
```

## 1. Machine neuve : réponse immédiate, rien de créé (US2)

```sh
time /tmp/bsms016 about | cat ; echo "code $?"
find $T -name 'bsms.db*'
```

Résultat attendu :
- moins d'une seconde, code 0 ;
- lignes `base`, `file`, `reçus` et `journal` : « pas encore de base » ou « — » ;
- aucun fichier `bsms.db*` créé ;
- aucune séquence d'échappement (`| cat`).

## 2. Bluetooth indisponible (US2 §2)

```sh
DBUS_SYSTEM_BUS_ADDRESS=unix:path=/nonexistent time /tmp/bsms016 about | cat
```

Résultat attendu : ligne `bluetooth` « indisponible : le service bluetooth tourne-t-il ? »,
ligne `téléphone` indisponible, ligne `d-bus` « système ✗ », moins d'une seconde, code 0.

Sans bus de session :

```sh
DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent /tmp/bsms016 about | cat
```

Résultat attendu : ligne `obex` « pas de bus de session (SSH ?) : aucun envoi possible »,
ligne `d-bus` « session ✗ », ligne `godbus` toujours renseignée, code 0.

## 3. Démo en marche : état complet (US1)

```sh
/tmp/bsms016 demo --port 8091 &      # autre terminal de préférence
sleep 3
BSMS_DB=$T/.config/bsms/demo/bsms.db /tmp/bsms016 about | cat
```

Résultat attendu :
- `base` mentionne `démo` ;
- `file` et `reçus` donnent des nombres cohérents avec `bsms queue list` et `bsms inbox list`
  sur la même base ;
- `service` est « en marche · 127.0.0.1:8091 · depuis … » ;
- `journal` donne le nombre d'événements et le dernier.

Arrêter la démo (Ctrl-C), puis relancer `about` : `service` est « arrêté depuis … ».

## 4. Terminal interactif : animation puis présentation (US1 §5)

Dans un vrai terminal, lancer `/tmp/bsms016 about`. Résultat attendu :
- la bulle part du PC et arrive quand tout est prêt, en moins d'une seconde au total ;
- puis le grand logo ᛒ s'affiche à gauche, avec les lignes en couleur et la palette ;
- une touche passe l'animation.

Réduire la fenêtre à 50 colonnes et relancer : logo compact puis lignes dessous, aucune ligne
coupée par le terminal.

## 5. JSON et compatibilité (US3)

```sh
BSMS_DB=$T/.config/bsms/demo/bsms.db /tmp/bsms016 about --json | uv run --no-project python -m json.tool | head -30
/tmp/bsms016 version --json
```

Résultat attendu :
- JSON valide, avec `version` à la racine, à la même valeur que `bsms version --json` ;
- les sections `system`, `bluetooth`, `phone`, `database`, `queue`, `inbox`, `serve` et
  `journal` sont présentes, chacune avec `available`.

## 6. Confidentialité (US4)

```sh
BSMS_DB=$T/.config/bsms/demo/bsms.db /tmp/bsms016 about --mask | cat
BSMS_DB=$T/.config/bsms/demo/bsms.db /tmp/bsms016 about | grep -E '\+687|\+33' ; echo "numéros : $?"
```

Résultat attendu :
- avec `--mask` : en-tête `•••@•••`, « téléphone masqué », note « affichage masqué » en fin de
  sortie ;
- sans `--mask` : aucun numéro (`grep` renvoie 1) ;
- chemin de la base en `~/…`.

## Nettoyage

```sh
chmod -R u+w $T; rm -rf $T /tmp/bsms016
```
