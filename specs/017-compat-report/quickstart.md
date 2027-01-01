# Quickstart : valider `bsms compat`

Prérequis : Go 1.27. Les tests n'utilisent qu'un faux téléphone et des données fictives
(+6870000xx, prénom « Alice »).

## Tests automatisés

```bash
CGO_ENABLED=0 go test -run 'Compat' -count=1 .
CGO_ENABLED=0 go test -count=1 ./...
```

Scénarios couverts (voir [contracts/cli.md](./contracts/cli.md)) :

1. **Téléphone joignable** : trois vérifications OK, marque Samsung déduite de 0x0075, profils
   nommés, lien contenant `marque=Samsung`, `devices=Oui` et `check=OK`. Aucun `Send` ni
   `Message` appelé (US1).
2. **Nom Bluetooth « Galaxy S23 »** : Entrée à la question du modèle donne `modele=Galaxy S23` ;
   le nom « Téléphone de Alice » remplacé par « Pixel 8a » : « Alice » n'apparaît ni dans le
   texte, ni dans le JSON, ni dans le lien (US1, US3).
3. **Ouverture refusée** : `check` en Échec avec la raison, sans adresse Bluetooth ; `inbox`
   Non testé ; code 0 ; lien présent (US2).
4. **Aucun téléphone** : devices Non, les autres Non testé, lien présent (US2).
5. **Plusieurs téléphones hors terminal** : code 2 (US2).
6. **Sans terminal, avec options, en `--json`** : aucune question, un seul objet JSON valide
   (US4).
7. **Base de démo** : code 1 (FR-012).
8. **Détails très longs** : lien ≤ 8 000 caractères, `details` raccourci d'abord (FR-010).
9. **Identifiant 0x000F (Broadcom) ou `usb:`** : marque non déduite et demandée (R2).

## Vérification manuelle (téléphone réel, lecture seule)

```bash
bsms compat
```

À vérifier :
- aucun SMS envoyé ni marqué lu ;
- le lien ouvre le formulaire pré-rempli, sans adresse, numéro ni nom d'utilisateur ;
- le champ « Rapport bsms compat » est rempli.
