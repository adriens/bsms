# Contract: `bsms send` par la file

## Comportement

`bsms send [options] <destinataire> [texte|-]`, `bsms send "texte"`, `… | bsms send` :

1. vérifications actuelles (destinataire, opt-out, texte, confirmation de groupe) ;
2. mise en file (un SMS par destinataire), priorité `--priority` (défaut `low`), échéance
   `--ttl` (défaut 24h) ;
3. sauf `--no-poll` : passe immédiate de toute la file, ou suivi de `bsms serve` s'il traite
   cette base, au plus `--timeout`.

`--queue` est accepté et sans effet supplémentaire. `--dry-run` ne met rien en file ; il refuse
`--queue`, `--no-poll`, `--priority`, `--ttl` (code 2).

## Sorties

```text
$ bsms send +687000001 "Bonjour"
✓ en file #12 (file default, priorité low) pour +687 00.00.01, échéance 2027-01-02 19:58
✓ #12 accepté par le téléphone …          # affichage de la passe (queue poll)

$ uptime | bsms send                       # phone.number réglé
→ à toi-même (+687 00.00.09)
✓ en file #13 …
```

- `--json` : `{"queued":true,"sms":{…},"poll":{…}}` (groupe : `"group"`, `"sms":[…]`,
  `"excluded"`) ; `--no-poll` : sans `"poll"`.
- Codes : 0 envoyé, 4 encore en attente, 1 rejeté, 3 inconnu, 2 usage.
- L'ancien JSON `{"result":"accepted",…}` et la sortie « accepté par le téléphone pour … »
  de l'envoi direct disparaissent.

## Sans argument

```text
$ uptime | bsms send                       # sans phone.number
bsms: … pour t'envoyer un SMS avec bsms send "texte" : bsms config set phone.number <numéro>
$ bsms send                                # au terminal
bsms: destinataire manquant : bsms send <destinataire> "texte", ou bsms send "texte" pour t'envoyer un SMS
```

Code 2, rien n'est mis en file.
