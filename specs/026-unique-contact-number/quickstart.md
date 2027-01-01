# Quickstart : valider 026

Données fictives uniquement, base temporaire (`BSMS_DB`).

## 1. Refus à l'ajout

```sh
export BSMS_DB=$(mktemp -d)/bsms.db
bsms contact add maman +687000001 --email maman@exemple.nc
bsms contact add claire +687000001; echo $?                              # 2, nomme maman
bsms contact add claire +687000002 --email Maman@Exemple.nc; echo $?     # 2, nomme maman
bsms contact edit maman --note "ok"; echo $?                             # 0
```

## 2. Mise à jour d'une base avec doublons

Base de schéma 7 construite par le test de migration (`store_test.go`) avec `papa` et `mamie` au même numéro, et `jean` et `jeanne` au même e-mail.

- ouverture → `papa` gardé, groupes réunis, note de `mamie` reprise, `mamie` absent ;
- `jeanne` a perdu l'e-mail, `jean` le garde ;
- copie `*.avant-fusion-*` et son `.txt` présents, mode 0600 ;
- événement `contacts_merged` avec `count = 1`, `events = 1` ;
- deuxième ouverture : aucun message.

## 3. Base saine

Ouverture d'une base de schéma 7 sans doublon : aucune copie, aucun message, contacts identiques.

## 4. Échec annulé

Test qui force une erreur dans `mergeDuplicates` : schéma toujours 7, contacts identiques, erreur « migration 8 ».

## 5. Plus d'ambiguïté

SMS reçu et STOP d'un numéro connu après fusion : attribués à `papa`, `from.ambiguous` vaut `[]`.

## 6. Contrôles

```sh
gofmt -l . && go vet ./... && go test ./...
```
