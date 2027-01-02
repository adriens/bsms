# Quickstart : valider l'historique SMS du téléphone

Automatique : `TMPDIR=~/.cache/b28/tmp go test -count=1 .`. Les tests couvrent :
- l'import silencieux ;
- la reprise ;
- les doublons ;
- la relève des envoyés, en direct et rattrapés ;
- les vues de reporting et les mesures.

Démo (HOME isolé) : `bsms demo` relève aussi les envoyés du téléphone simulé ; les SMS
envoyés depuis la console ne doivent pas apparaître en double dans `queue history --origin all`.
L'import reste refusé sur la base de démo (code 1).

Manuel, vrai téléphone, lecture seule, accepté par l'utilisateur :

1. `bsms import phone --since 7d -v`. Attendu : le dossier `telecom/msg/sent` est lu (R1), aucun SMS
   n'est marqué lu sur le téléphone, et les SMS tapés sur le téléphone ont `origin: phone`.
2. Avec `serve` lancé, taper un SMS sur le téléphone. Attendu : un événement `phone_sent` en moins
   d'une période `inbox.interval` (SC-003).
