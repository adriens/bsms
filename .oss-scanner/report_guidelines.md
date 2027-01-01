# Rédaction des rapports

## Forme et longueur
- Une page au plus, avec ces sections dans cet ordre : Résumé, Versions et
  configuration concernées, Position de l'attaquant, Reproduction, Impact,
  Correctif proposé.
- Une seule cause racine par rapport.

## Ce que chaque rapport indique
- La commande, la route HTTP ou l'entrée (SMS reçu, fichier vCard, argument)
  qui atteint le code fautif, avec le fichier et la fonction.
- La position de l'attaquant : réseau mobile (expéditeur de SMS), page web
  dans le navigateur, autre utilisateur local, téléphone appairé.
- Une reproduction exécutable sans téléphone : un test Go (`go test -run …`),
  ou une commande contre `bsms demo`.
- Aucun vrai numéro de téléphone : utiliser des numéros fictifs de la forme
  +6870000xx.

## Style
- Texte en français de préférence, l'anglais est accepté.
- Titre qui commence par le composant : `api:`, `web:`, `bmessage:`, `vcard:`,
  `queue:`, `store:`, `cli:`.
