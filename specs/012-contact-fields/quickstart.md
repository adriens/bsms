# Quickstart : valider la fiche contact enrichie

Tout se fait sur une base temporaire (`BSMS_DB`), sans téléphone ni envoi réel (principe IV).
Numéros fictifs uniquement.

## Prérequis

```bash
task build                       # ou go build -o ./bsms .
export BSMS_DB=$(mktemp -d)/bsms.db
```

## 1. Migration sans perte (US4, SC-001, SC-005)

1. Avec le binaire de la version précédente (`brew` 0.13.x), créer un contact :
   `bsms contact add rastadidi +687000001 --name "Rastadidi"`.
2. Avec le nouveau binaire : `./bsms contact show rastadidi --json`.
   **Attendu** : `display_name` et `name` valent « Rastadidi », nouveaux champs `null`,
   `sms_opt_out` `false`.
3. `./bsms contact edit rastadidi --name "Didi"` puis `show` : `display_name` vaut « Didi ».

## 2. Champs et validation (US1, US3)

```bash
./bsms contact add jeanne +687000002 --first-name Jeanne --last-name Fictive \
  --client-id CRM-0001 --email Jeanne@EXAMPLE.nc --organization "Exemple SARL" \
  --title Gérante --birthday=--12-31 --language FR-nc
./bsms contact show jeanne --json
```

**Attendu** : `label` « Jeanne Fictive », e-mail `Jeanne@example.nc`, langue `fr-NC`.

- `./bsms contact show --client-id CRM-0001` → jeanne ; `--client-id crm-0001` → code 1.
- `./bsms contact add paul +687000003 --client-id CRM-0001` → code 1, cite jeanne.
- `--birthday 31/12/1990`, `--email jeanne@`, `--language français` → code 2, rien d'écrit.
- `./bsms contact list crm-0` et `./bsms contact list exemple` → jeanne.
- Écriture directe invalide refusée par la base (SC-004) :
  `uv run --no-project python -c "import sqlite3,os; sqlite3.connect(os.environ['BSMS_DB']).execute(\"UPDATE contact SET birthday='2000-02-30'\")"`
  → `CHECK constraint failed`.

## 3. Refus des SMS (US2, SC-002)

```bash
./bsms contact edit jeanne --sms-opt-out
./bsms group create famille jeanne rastadidi
./bsms send jeanne "Test"                        # code 1, rien en file
./bsms send +687000002 "Test"                    # code 1 (numéro reconnu)
./bsms send --dry-run --force famille "Test"     # rastadidi seul, jeanne « exclue »
./bsms send --queue --no-poll --force famille "Test" && ./bsms queue list --json
                                                 # 1 SMS (rastadidi)
./bsms send --queue --no-poll --ignore-opt-out jeanne "Confirmation" # en file, ignore_opt_out: true
```

SMS déjà en file (FR-009c), sans téléphone : `./bsms contact edit jeanne --sms-opt-out=false`,
`./bsms send --queue --no-poll jeanne "Plus tard"`, puis `./bsms contact edit jeanne --sms-opt-out`,
puis `./bsms queue poll` (l'annulation a lieu même si le téléphone est injoignable) → le SMS passe `cancelled`,
cause « refus des SMS du destinataire » ; celui avec `--ignore-opt-out` reste en attente.

API : `./bsms serve --no-poll --port 18080` puis
`curl -u user:pass -H 'Content-Type: application/json' -d '{"textMessage":{"text":"x"},"phoneNumbers":["jeanne"]}' http://127.0.0.1:18080/messages`
→ 400 ; avec `"ignoreOptOut": true` → 202.

## 4. Import vCard (US5)

Fichier fictif `fiche.vcf` (N, FN identique, EMAIL;TYPE=pref, ORG, TITLE, BDAY:--1231, BDAY
invalide dans une 2ᵉ fiche) → `./bsms contact import fiche.vcf --dry-run` puis sans `--dry-run` :
champs repris, `display_name` vide si FN = « Prénom Nom », note « anniversaire illisible ignoré »
pour la 2ᵉ fiche ; `--replace` conserve `client_id` et le refus.

## 5. Contrôles

```bash
task lint test build             # gofmt, go vet, go test (dont -race)
./bsms serve --no-poll --port 18080 2>serve.log & …requêtes ci-dessus… ; kill %1
grep -c 'CRM-\|@example\|Fictive' serve.log   # 0 : aucun champ de contact dans le journal
```
