# Quickstart: valider les sauvegardes programmées et de version

Tout se fait dans un `HOME` temporaire, jamais sur la vraie base (constitution IV).

```bash
export T=$(mktemp -d ~/.cache/bsms029.XXXX) HOME=$T XDG_DATA_HOME=$T/data
B=$T/data/bsms/backups
```

## 1. Réglage du calendrier

```bash
bsms config get backup.schedule              # 0 */3 * * *
bsms config set backup.schedule "0 2 * * *"  # code 0
bsms config set backup.schedule "toutes les 3h"; echo $?   # 2, message avec exemples
bsms config get backup.schedule              # 0 2 * * * (inchangé)
bsms config get backup.keep                  # 56
```

## 2. Copie de version

```bash
go build -ldflags "-X main.version=0.42.0" -o $T/old . && go build -ldflags "-X main.version=0.43.0" -o $T/new .
$T/old queue list >/dev/null                 # base neuve : aucune copie
ls $B 2>/dev/null | wc -l                    # 0
$T/new queue list >/dev/null                 # nouvelle version : une copie
ls $B                                        # bsms-…-version-0-42-0-vers-0-43-0.db
$T/new queue list >/dev/null; ls $B | wc -l  # toujours 1
$T/new events | grep 'base sauvegardée'
```

Échec de la copie : `chmod 000 $B`, reconstruire en `0.44.0`, lancer une commande → code 1,
message « la base n'a pas été modifiée » ; `chmod 700 $B`.

## 3. Copies programmées et rattrapage

```bash
bsms config set backup.schedule "* * * * *"  # chaque minute, pour l'essai
bsms serve --port 8097 &                     # copie de rattrapage dans la minute
sleep 130; ls $B | grep -c -- -auto.db       # ≥ 2
curl -s localhost:8097/metrics | grep bsms_backup_last_timestamp_seconds
bsms config set backup.schedule off; sleep 70; ls $B | grep -c -- -auto.db   # n'augmente plus
kill %1
```

## 4. Tests automatiques

```bash
go test -run 'Cron|Backup|Version|Schedule' .
```

Attendus : table de l'analyseur cron (valides, invalides, `prev` à travers jours, mois, années
bissextiles et changement d'heure), rotation séparée (56 / 5), copie de version unique à deux
processus, copie programmée qui ne bloque pas un envoi.

## Nettoyage

```bash
rm -rf "$T"
```
