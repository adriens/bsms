# Quickstart: valider la fenêtre de déclenchement

1. `go test -count=1 -run 'TestInboxLate|TestInboxLiveWindow' .` : SMS de 3 j, 2 j et 1 h ;
   un seul `sms_received`, une ligne `inbox.file`, un `inbox_late` (count 2) ; fenêtre 0 :
   trois `sms_received` ; STOP en retard marqué ; mesh : pas de transfert en retard.
2. `bsms config set inbox.live_window 30m` → code 2 ; `3d` → accepté ; `bsms about --json`
   montre `live_window`.
3. Suite complète : `TMPDIR=~/.cache/b28/tmp go test -count=1 .` (SC-003 : rien d'autre ne
   change).
