# Modèle de menace de bsms

## Ce que fait le projet et où entre l'entrée non fiable

bsms est une CLI et une API locale Linux, en Go pur (un seul module, `package main`
à la racine), qui envoie et reçoit des SMS via un téléphone Android appairé en
Bluetooth (profil MAP, par OBEX sur D-Bus/BlueZ). Les données vivent dans une base
SQLite locale (`~/.config/bsms/bsms.db`, ou `$BSMS_DB`).

Entrées non fiables, par ordre d'importance :

1. **SMS reçus** : le contenu et l'expéditeur d'un SMS sont choisis par n'importe
   qui sur le réseau mobile. Ils arrivent en bMessage (`parseBMessage`,
   bmessage.go, appelé depuis obex.go), sont stockés en base (inbox.go) et
   affichés dans le terminal (CLI, TUI `bsms console`), l'API JSON et la console
   web HTML/htmx (web.go, templates sous web/ui/).
2. **L'API HTTP locale `bsms serve`** (api.go, serve.go, web.go) : elle n'écoute
   que sur 127.0.0.1 et [::1], refuse un en-tête Host autre que la boucle locale
   (contre le DNS rebinding), et protège par authentification Basic
   (`api.user`/`api.password`) les routes qui envoient, lisent ou suppriment des
   SMS. Un attaquant réaliste est une page web ouverte dans le navigateur de
   l'utilisateur, ou un autre utilisateur local de la machine.
3. **Fichiers vCard importés** par `bsms contact import` (`parseVCards`, vcard.go) :
   souvent exportés d'un téléphone ou reçus d'un tiers.
4. **Arguments de la CLI et numéros de téléphone** (`normalizeNumber`,
   `normalizeContactNumber`) et les textes de SMS saisis (segments.go).
5. **Réponses du téléphone et de BlueZ sur D-Bus** (obex.go) : un téléphone
   appairé malveillant ou défectueux peut renvoyer des propriétés ou des listings
   inattendus.

## Composants qui comptent le plus / le moins

- Comptent le plus : l'authentification et le contrôle du Host de l'API, le rendu
  HTML de la console web (échappement, CSP), le parsing bMessage et vCard,
  l'accès SQLite (requêtes paramétrées), la file d'envoi (queue.go, qui ne doit
  jamais envoyer un SMS deux fois ni à un destinataire non demandé).
- Le masquage (`--mask`, `BSMS_MASK=1`, mask.go) et `bsms about` ne doivent jamais
  afficher de numéro, de texte de SMS ni de nom de contact quand ils le promettent :
  une fuite est un défaut de confidentialité, dans le périmètre.
- Comptent moins : le mode démo (`bsms demo`, demo*.go), qui n'utilise ni téléphone
  ni Bluetooth et a ses propres identifiants publics `demo`/`demo` par conception ;
  l'animation et le rendu du logo.
- Hors périmètre : les dépendances (cobra, bubbletea, modernc sqlite, godbus) sauf
  si bsms les utilise mal ; BlueZ, obexd et le téléphone eux-mêmes ; la chaîne de
  publication (.goreleaser.yaml, workflows GitHub).

## Comment l'exercer

- `go test ./...` : les tests tournent sans Bluetooth, avec un faux téléphone
  (cli_test.go, `fakePhone`) et un téléphone simulé (demo_phone.go).
  bmessage_test.go, vcard_test.go, api_test.go, web_test.go et serve_test.go
  sont de bons points de départ.
- `bsms demo` lance l'API et la console web en simulation sur 127.0.0.1:8090,
  identifiants `demo`/`demo`, avec des SMS reçus fictifs :
  `curl -u demo:demo -X POST 127.0.0.1:8090/messages -H 'Content-Type: application/json' -d '{"textMessage":{"text":"x"},"phoneNumbers":["demo-01"]}'`.
- Un SMS reçu hostile se simule en insérant une ligne dans la table `inbox` d'une
  base de test, ou en passant un bMessage forgé à `parseBMessage`.

## Notation de la sévérité

- **Critique** : exécution de code, ou envoi de SMS / lecture des SMS par un
  attaquant distant sans identifiants (par exemple depuis le réseau, ou depuis
  le contenu d'un SMS reçu).
- **Élevée** : contournement de l'authentification ou du contrôle du Host de
  l'API ; XSS dans la console web à partir d'un SMS reçu ou d'un contact
  importé ; CSRF qui fait envoyer un SMS ; injection SQL ; envoi d'un SMS en
  double ou à un mauvais destinataire provoqué par une entrée ; lecture ou
  écriture de fichiers hors de la base par une entrée.
- **Moyenne** : déni de service (panique, mémoire ou CPU non bornés, blocage de
  la file) à partir d'un SMS reçu, d'un vCard ou d'une requête HTTP ; fuite de
  numéros, de textes ou de noms malgré `--mask` ou dans `bsms about` ; séquences
  d'échappement terminal injectées par un SMS reçu et rendues telles quelles.
- **Faible** : fuite d'informations vers un attaquant qui a déjà le même
  utilisateur Unix ; messages d'erreur trop bavards.

## À laisser de côté

- Un attaquant root ou qui tourne sous le même utilisateur que bsms (il lit déjà
  la base et la configuration).
- Les identifiants `demo`/`demo` du mode démo, publics par conception.
- L'absence de TLS sur l'API : elle n'écoute que sur la boucle locale.
- Le mot de passe de l'API stocké en clair dans la base (fichier en 0600), et
  affiché par `bsms config get api.password` : choix documenté.
