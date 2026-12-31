# Quickstart: affichage animé de `queue poll`

Base jetable et numéros fictifs uniquement.

```bash
export BSMS_DB=$(mktemp -d)/bsms.db
CGO_ENABLED=0 go build -o /tmp/bsms . && export PATH=/tmp:$PATH
for i in 1 2 3; do bsms send --queue +68700000$i "essai $i"; done
```

## 1. Passe animée (terminal)

`bsms queue poll` : ligne « connexion », puis « envoi #1 (low) 1/3 »…, une ligne ✓/✗ par SMS,
tableau final ; code 0 (ou 4 si le téléphone est absent).

## 2. Journal inchangé hors terminal

```bash
bsms queue poll 2>err.txt >out.txt; cat out.txt   # « file default : … », pas de séquence ESC
bsms queue poll --plain                           # dans un terminal : comme la v0.3.2
bsms queue poll --json                            # objet JSON inchangé
```

## 3. Mode continu

`bsms queue poll --watch` avec le Bluetooth coupé : compte à rebours du nouvel essai ;
rallumer : « ↻ téléphone de retour », envois ; Ctrl-C : ligne effacée, curseur visible,
récapitulatif de session.

## 4. Aucun contact

```bash
script -qc "bsms queue poll --watch" /dev/null </dev/null & sleep 5; kill %1
# la capture ne contient ni +687 ni alias ni texte
```

Voir [contracts/cli.md](./contracts/cli.md).
