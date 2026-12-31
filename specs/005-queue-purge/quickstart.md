# Quickstart: Vider la file et effacer un SMS

Toujours sur une base jetable : jamais sur `~/.config/bsms/bsms.db`.

```bash
export BSMS_DB=$(mktemp -d)/bsms.db
go build -o /tmp/bsms .
for i in 1 2 3; do /tmp/bsms send --queue +687000001 "test $i"; done
/tmp/bsms send --queue --priority urgent +687000002 "urgent"
```

## 1. Vider la file (US1)

```bash
/tmp/bsms queue purge              # annonce 4 SMS (urgent 1, high 0, low 3) ; répondre n → rien ne change
/tmp/bsms queue list               # toujours 4 SMS
/tmp/bsms queue purge </dev/null   # hors terminal sans --force → code 2
/tmp/bsms queue purge              # répondre o → « 4 SMS retirés de la file default »
/tmp/bsms queue purge              # « file default déjà vide », code 0
```

## 2. Effacer par numéro (US2)

```bash
/tmp/bsms send --queue +687000001 "a"          # #5
/tmp/bsms queue cancel 5                       # passe en historique (annulé)
/tmp/bsms send --queue +687000001 "b"          # #6
/tmp/bsms queue delete 5                       # terminé : « #5 effacé », sans question
/tmp/bsms queue delete '#6' 99 --force         # « #6 effacé », « #99 introuvable », code 1
/tmp/bsms queue history                        # #5 absent
```

## 3. Tout effacer sauf les contacts (US3)

```bash
/tmp/bsms contact add tester +687000001
/tmp/bsms send --queue tester "c"; /tmp/bsms queue cancel 7
/tmp/bsms queue purge --all --force --json     # removed par état, ids
/tmp/bsms queue history; /tmp/bsms contact list  # historique vide, contact présent
```

## 4. Tests automatiques

```bash
gofmt -l . && go vet ./... && go test ./...
```

Couvrent : atomicité face à `claimNext`, instantané (SMS ajouté après l'annonce non retiré),
`sending` intact, rejeu intact, contacts/groupes/réglages intacts, codes 0/1/2, JSON, absence de
numéro et de texte dans toutes les sorties.
