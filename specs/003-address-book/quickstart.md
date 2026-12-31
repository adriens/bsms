# Quickstart: valider le carnet d'adresses

Base jetable et numéros fictifs uniquement. Détails des sorties : [contracts/cli.md](./contracts/cli.md),
[contracts/json-output.md](./contracts/json-output.md) ; modèle : [data-model.md](./data-model.md).

## Prérequis

```bash
go build -o /tmp/bsms . && export PATH=/tmp:$PATH
export BSMS_DB=$(mktemp -d)/bsms.db
```

## 1. Tests automatisés

```bash
gofmt -l . && go vet ./... && go test ./...
```

Attendu : aucun fichier listé, tests verts (téléphone simulé, bases `t.TempDir()`).

## 2. Indicatif et contacts

```bash
bsms config set country +33
bsms contact add lucie "06 39 98 00 01"            # → +33639980001 (plage fictive ARCEP)
bsms config set country +687
bsms contact add michele +687000001 --name "Michèle"
bsms contact add Michele +687000009                  # code 2 : alias déjà utilisé
bsms contact add 2pac +687000002                     # code 2 : règle d'alias rappelée
bsms contact list mich
bsms contact show michele --json
```

## 3. Envoi par alias (sans téléphone)

```bash
bsms send --dry-run michele "Test"                   # affiche Michèle (+687000001)
bsms send --queue michele "Test" && bsms queue list  # destinataire « michele (+687000001) »
bsms send --dry-run michel "Test"; echo $?           # 2 + suggestion « michele »
bsms contact edit michele --number +687000003
bsms queue list                                      # le SMS en file garde +687000001
```

## 4. Groupes

```bash
bsms contact add paul +687000002
bsms contact add jumeau +687000002                   # même numéro que paul
bsms group create famille michele paul jumeau
bsms group create michele                            # code 2 : nom déjà pris par un contact
bsms send --queue famille "Dîner" </dev/null; echo $?          # 2 : --force requis
bsms send --queue --force famille "Dîner" && bsms queue list   # 2 SMS (numéros distincts)
bsms contact rm paul && bsms group show famille      # paul retiré du groupe
```

Dans un terminal, `bsms send --queue famille "Dîner"` affiche la liste et `[o/N]` ;
Entrée → `envoi annulé`, code 1.

## 5. Import vCard

```bash
bsms contact import testdata/contacts-21.vcf --dry-run  # résumé, rien d'écrit
bsms contact import testdata/contacts-21.vcf
bsms contact import testdata/contacts-21.vcf            # tout « ignoré » (déjà présents)
bsms contact import testdata/contacts-21.vcf --replace
```

## 6. Aide à la saisie

```bash
source <(bsms completion bash)
bsms send mi<Tab>                                    # → michele
bsms contact add                                     # assistant ; Ctrl+C → rien enregistré
bsms contact add </dev/null; echo $?                 # 2 + forme non interactive
bsms contact --help                                  # exemples fictifs
```

## 7. Migration d'une base 002

Copier une base créée par la v0.2.0 (avec SMS en file), lancer `bsms queue list` : les SMS
existants sont intacts, `alias` vaut `null` en JSON.

## 8. Journaux

```bash
timeout 10 bsms queue poll --watch --json 2>&1 | grep -E 'michele|\+687' ; echo $?   # 1 : aucune occurrence
```

## Nettoyage

```bash
rm -rf "$(dirname "$BSMS_DB")" /tmp/bsms
```
