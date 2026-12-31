# Quickstart : valider le mode masqué

Données fictives uniquement (+6870000xx, `example.nc`) ; aucun SMS réel.

## Préparation

```bash
export BSMS_DB=$(mktemp -d)/bsms.db
bsms contact add marie +687000012 --first-name Marie --last-name Dupont \
  --email marie@example.nc --client-id CRM-0001
bsms contact add paul +687000034 --first-name Paul --last-name "de la Fontaine"
bsms group add equipe marie paul
```

## Scénarios

1. **Inchangé sans masque (FR-015, SC-003)** : `go test ./...` (tests golden) ; `bsms contact
   list` affiche « Marie Dupont » et « +687000012 ».
2. **CLI masqué (US1)** : `export BSMS_MASK=1` puis `bsms contact list`, `bsms contact show
   marie`, `bsms group show equipe`, `bsms queue history` → « Marie D. », « Paul F. »,
   « +687 •••• 12 », « m•••@•••.nc », « ••• » ; aucun « Dupont » ni « 687000012 » (SC-001).
3. **JSON complet (FR-009a)** : `bsms contact show marie --json` → numéro complet sur stdout,
   avertissement sur stderr.
4. **Option ponctuelle** : `BSMS_MASK=1 bsms --mask=false contact list` → non masqué.
5. **Variable invalide** : `BSMS_MASK=x bsms contact list; echo $?` → 2.
6. **Erreur masquée** : `BSMS_MASK=1 bsms send +687000099 test` sur un numéro refusé ou
   invalide → le numéro du message d'erreur est masqué.
7. **Console (US2)** : `bsms demo` puis la console ; `m` → indicateur et masquage immédiats ;
   `e` sur un contact → message, aucun formulaire ; `m` de nouveau → affichage complet.
8. **Web (US3)** : `BSMS_MASK=1 bsms demo` ; ouvrir le tableau de bord → badge « masqué » ;
   `curl` sur l'API → réponses complètes.
9. **Indicateur (US4)** : `BSMS_MASK=1 bsms version` → ligne « affichage masqué ».
10. **Envoi réel inchangé (SC-004)** : couvert par les tests avec `fakePhone` (numéro reçu par le
    faux téléphone = numéro complet).

## Validation

```bash
task lint && task test build && go test -race ./...
```
