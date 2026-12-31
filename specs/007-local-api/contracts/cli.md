# Contrat CLI

## bsms serve

```text
bsms serve [--port 8080] [--no-poll] [--device MAC] [--timeout 30s] [--json] [--verbose]
```

Démarrage (stderr, hors terminal, logfmt) :

```text
time=2026-12-31T09:30:00+11:00 level=INFO msg="API bsms" url="http://127.0.0.1:8080 http://[::1]:8080" docs=http://127.0.0.1:8080/docs/ user=bsms password="bsms config get api.password"
time=2026-12-31T09:30:00+11:00 level=INFO msg="traitement de la file : actif" queue=default
```

- Dans un terminal : carte d'accueil (logo, version, adresses, documentation,
  identifiants, file et état de l'envoi), puis lignes `HH:MM:SS  NIVEAU  texte`
  colorées, avec une ligne `── AAAA-MM-JJ ──` à chaque changement de jour.
- `--no-poll` : « traitement de la file : désactivé (les messages restent en file) » au
  niveau WARN.
- Ensuite : journal de `queue poll --watch` (événements) + une ligne par requête
  (`level=INFO msg=requête method=POST route=/messages status=202 duration_ms=12`).
  Niveaux : WARN pour un 4xx, un SMS rejeté ou expiré, une connexion impossible ;
  ERROR pour un 5xx ou un résultat inconnu ; INFO sinon. `--json` : JSON Lines sur
  stdout, inchangé.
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

`api.user`, `api.password` ajoutés aux réglages ; `config get` affiche
`api.password = ********`.
