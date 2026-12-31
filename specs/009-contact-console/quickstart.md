# Quickstart: Carnet et groupes dans la console

Validation manuelle sur une base temporaire, avec des données fictives. Aucun SMS n'est envoyé :
ne pas appuyer sur `p` (passe).

## Préparation

```bash
export BSMS_DB=$(mktemp -d)/bsms.db
go build -o /tmp/bsms . && alias bsms=/tmp/bsms
bsms config set country +687
bsms contact add jeanne +687000001 --first-name Jeanne --last-name Fictive --client-id CRM-0001
bsms contact add jean +687000002 --display-name "Jean Exemple" --sms-opt-out
bsms group create famille jeanne
```

## Scénarios

1. **Ouverture** : `bsms contact console` → onglet contacts actif, 2 lignes, compteurs
   `2 contacts · 1 refus · 1 groupe` ; `jean` marqué `refus`. `4`/`5`/`1` changent d'onglet ;
   `bsms console` s'ouvre sur la file.
2. **Filtre et fiche** : `/` `CRM-0001` Entrée → seule `jeanne` ; Entrée → fiche avec
   identifiant client et groupe `famille`.
3. **Ajout** : `a`, alias `marie`, numéro `00687000003` → aperçu `→ +687000003` ; e-mail `marie@` →
   erreur à droite ; corriger en `marie@example.nc` ; Ctrl-S → `marie ajouté (+687000003)`.
   Vérifier : `bsms contact show marie`.
4. **Règles** : `a`, alias `famille` → erreur (déjà un groupe) ; identifiant client `CRM-0001` →
   erreur en quittant le champ ; Échap → `abandonner ?` → `o`. Rien n'est créé
   (`bsms contact list`).
5. **Édition partielle** : sélectionner `jeanne`, `e`, vider « Prénom », changer l'organisation ;
   dans un autre terminal : `bsms contact edit jeanne --note "posée ailleurs"` ; Ctrl-S. Puis
   `bsms contact show jeanne` : prénom effacé, organisation changée, note « posée ailleurs »
   conservée.
6. **Refus** : sur `marie`, `x` → confirmation → `o` → colonne `refus` ; `x` encore → levée.
7. **Suppression** : sur `marie`, Suppr → confirmation → `o` → disparaît.
8. **Groupes** : `5`, `a` nom `amis` → créé ; Entrée → membres, Espace sur `jean` et `jeanne`,
   Espace encore sur `jean` → `bsms group show amis` : seule `jeanne`. `e` → renommer `copains` ;
   Suppr → confirmation → groupe supprimé, contacts conservés.
9. **Rafraîchissement** : console ouverte, dans un autre terminal
   `bsms contact add paul +687000004` → la ligne apparaît en moins de 2 s.
10. **Interruption** : `a`, taper un alias, Ctrl-C → `abandonner la saisie et quitter ?` → `o` →
    rien d'enregistré.
11. **Refus hors terminal** : `bsms contact console </dev/null | cat; echo $?` → message citant
    `bsms contact add, edit, rm, list et bsms group`, code 2.

## Automatisé

```bash
go test ./... -run 'TUI|Console'
task lint test build
```
