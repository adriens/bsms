# Rédaction des correctifs

## Taille et portée
- Aussi étroit que possible : corriger la cause à l'endroit où l'entrée est
  validée ou rendue, sans refactorisation ni changement de comportement visible
  hors du défaut.
- Rester en Go pur (CGO_ENABLED=0) et sans nouvelle dépendance.

## Style de code
- Formater avec gofmt ; `go vet ./...` doit passer.
- Peu de commentaires, seulement là où le code n'est pas évident, en anglais.
- Messages destinés à l'utilisateur en français, comme le reste de bsms.

## Tests
- Ajouter un test de non-régression dans le fichier `_test.go` voisin du code
  corrigé (par exemple bmessage_test.go, vcard_test.go, api_test.go).
- Le test doit échouer sans le correctif et tourner sans Bluetooth ni réseau.
- Données fictives uniquement (numéros +6870000xx).

## Branche et message de commit
- Contre la branche `main`.
- Message de commit sémantique en français :
  `fix(<composant>): <ce qui change>`.
