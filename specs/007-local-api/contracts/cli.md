# Contrat CLI

## bsms serve

```text
bsms serve [--port 8080] [--no-poll] [--device MAC] [--timeout 30s] [--json] [--verbose]
```

Démarrage (stderr) :

```text
API bsms : http://127.0.0.1:8080 et http://[::1]:8080 (documentation : /docs)
identifiants : utilisateur bsms, mot de passe : bsms config get api.password
traitement de la file : actif
```

- `--no-poll` : « traitement de la file : désactivé (les messages restent en file) » en
  avertissement.
- Ensuite : journal de `queue poll --watch` (événements) + une ligne par requête
  `POST /messages 202 12ms`. `--json` : JSON Lines sur stdout.
- Codes : 0 arrêt par Ctrl+C/SIGTERM ; 1 port occupé, autre `serve` sur la base, base
  illisible ; 2 usage (`--port` hors 0–65535).
- Erreurs : « port 8080 occupé : choisis-en un autre avec --port », « bsms serve tourne déjà
  pour cette base (port 8080) ».

## bsms send --queue avec serve

- `serve` actif avec envoi : ligne de mise en file inchangée, puis « pris en charge par bsms
  serve » ; résultat de ses SMS ; codes 0/1/3/4 ; `--timeout` borne l'attente. JSON : `poll`
  (bilan de ses SMS) + `"via": "serve"`.
- `serve --no-poll` actif ou absent : comportement v0.6.0.
- `--no-poll` : inchangé.

## bsms config

`api.user`, `api.password` ajoutés aux réglages ; `config list` affiche
`api.password = ********`.
