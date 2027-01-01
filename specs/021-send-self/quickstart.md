# Quickstart: Envoi à soi-même

Prérequis : bsms installé, téléphone appairé (`bsms setup`).

1. `bsms config get phone.number` : réglé (sinon `bsms config set phone.number +687…`).
2. `bsms send --dry-run "Test forme courte"` : ligne `→ à toi-même (…)`, bMessage adressé à ton
   numéro ; rien n'est envoyé.
3. Envoi réel, manuel et volontaire : `bsms send "Test forme courte"` → accepté par le
   téléphone, SMS reçu sur ton téléphone.
4. Formes inchangées : `bsms send <alias>` au terminal → « texte manquant » ;
   `echo ok | bsms send <alias> --dry-run` → destinataire = l'alias.
5. `bsms config unset phone.number` puis `bsms send "x"` → erreur avec la consigne, code 2 ;
   remettre le numéro ensuite.
6. Tests automatiques : `go test -p 1 -count=1 .`
