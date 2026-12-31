# Quickstart : valider `bsms serve`

Prérequis : `go build`, httpie (`uv tool run --from httpie http …` ou paquet), base jetable.

```sh
export BSMS_DB=$(mktemp -d)/bsms.db BSMS_DEVICE=00:11:22:33:44:55   # faux téléphone : rien ne part
./bsms contact add michele +687000002
./bsms serve --port 8080 &
PASS=$(./bsms config get api.password)
```

1. Santé et documentation (sans auth) :
   `http :8080/health` → `pass` ; ouvrir `http://127.0.0.1:8080/docs/` hors ligne.
2. Création : `http -a bsms:$PASS POST :8080/messages textMessage[text]=Bonjour
   phoneNumbers[]=+687000001 phoneNumbers[]=michele` → 202, `Pending` ×2.
3. Suivi : `http -a bsms:$PASS :8080/messages/<id>` → `Pending` (faux téléphone injoignable),
   journal « connexion impossible » sans numéro ni texte.
4. Anti-doublon : renvoyer avec `id=demo` deux fois → 202 puis 409.
5. Refus : `phoneNumbers[]=michel` → 400, suggestion `michele`, rien en file
   (`./bsms queue list`).
6. Sans auth → 401 ; `Host: evil.example` → 421.
7. CLI : `./bsms send --queue +687000003 "test"` → « pris en charge par bsms serve », code 4
   après `--timeout`.
8. Instance unique : second `./bsms serve` → code 1.
9. `--no-poll` : `/health` → `poll: warn`.
10. Écoute : `ss -ltn | grep 8080` → seulement 127.0.0.1 et [::1].
11. Arrêt : `kill %1` → code 0.

Démo réelle (manuelle, avec accord explicite) : sans `BSMS_DEVICE` factice ni `BSMS_DB`,
`http -a bsms:$PASS POST :8080/messages textMessage[text]="Salut" phoneNumbers[]=adrien`.
Attention : `serve` enverra aussi les SMS déjà en attente dans la vraie file.
