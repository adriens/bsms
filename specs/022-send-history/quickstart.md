# Quickstart: Tout envoi passe par la file

Automatique : `go test -p 1 -count=1 .` (faux téléphone, aucun SMS réel).

Manuel (par l'utilisateur, constitution IV — envoi réel accepté par lui seul) :

1. `bsms serve` lancé (ou son service), tableau de bord ouvert
   (`http://127.0.0.1:8080/dashboard`).
2. `uptime | bsms send` (avec `phone.number` réglé) : ligne `→ à toi-même`, `en file #id`,
   puis accepté ; le tableau de bord montre « soumis » puis « envoyé » (origine CLI ou serve) et
   la carte « Envoyés » augmente.
3. `bsms queue history --limit 3` : le SMS y figure, état envoyé.
4. Bluetooth du téléphone coupé : `bsms send <ton numéro> "test"` → code 4, SMS en attente ;
   Bluetooth rétabli : `serve` l'envoie, le tableau de bord le montre.
5. `bsms send` seul au terminal : erreur en français, code 2.
