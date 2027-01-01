# Contribuer à bsms

Les contributions sont bienvenues : rapports de bug, idées, documentation,
code.

## Avant de commencer

- Ouvre d'abord une [issue](https://github.com/adriens/bsms/issues) pour
  discuter d'un changement important.
- bsms vise la sobriété : binaire statique en pur Go (`CGO_ENABLED=0`),
  peu de dépendances, fonctionne sur une petite machine Linux ou un
  Raspberry Pi.
- Les tests n'envoient jamais de vrai SMS et n'utilisent que des numéros
  fictifs (`+6870000xx`).

## Vérifier

```sh
task lint test build
```

## Licence et CLA

bsms est sous licence [AGPL-3.0-only](LICENSE). En contribuant, tu
acceptes que ta contribution soit publiée sous cette licence. Le [CLA](CLA.md),
qui permettra aussi au mainteneur de proposer bsms sous une autre licence,
n'est pas encore demandé automatiquement : sa signature par un robot reviendra
plus tard (#104).
