# Implementation Plan: Historique SMS du téléphone (import et synchro des envoyés)

**Branch**: `032-phone-sms-history` | **Date**: 2027-01-03 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/032-phone-sms-history/spec.md`

## Summary

- MAP : la session sait lister aussi le dossier `telecom/msg/sent` (`Sent`), en lecture seule,
  avec la même pagination par date que `Inbox`. Le téléphone simulé gagne une boîte « envoyés »,
  alimentée par ses propres envois (doublons testables).
- Base, migration 14 :
  - nouvelle table `phone_sent` (SMS envoyés depuis le téléphone, toujours terminés, hors file) ;
  - trace `phone_seen` (poignée du dossier « envoyés » déjà traitée → `phone_sent` ou `sms` rapproché) ;
  - colonne `imported` sur `inbox` ;
  - compteur `bsms.phone.sent` ;
  - déclencheur des reçus qui ignore les importés ;
  - vues `fact_message`, `dim_correspondent` et `agg_message_minute` recréées avec la branche téléphone
    et la date de prise en charge.
- `bsms import phone [--since all|<durée>]` : pages de 100 du plus récent au plus ancien, reçus
  puis envoyés, un lot = une transaction, reprise naturelle par les traces. Silencieux (reçus
  lus, `imported = 1`, ni événement, ni mesh, ni `inbox.file`, ni STOP appliqué). Un seul
  événement `history_imported` avec les compteurs. Les STOP trouvés sont listés dans le résumé.
  Refusé si `serve` tourne (code 1) et sur une base de démo.
- `serve` : `fetcher.run` relève aussi les envoyés depuis `inbox.since`, dès que `inbox.enabled`.
  Un SMS en direct produit l'événement `phone_sent`, un SMS hors de `inbox.live_window` entre dans le
  récapitulatif `phone_sent_late`, et un SMS de bsms retrouvé est rapproché au lieu d'être ajouté.
- `queue history --origin bsms|phone|all` (défaut `bsms` : sortie inchangée) ; JSON avec
  `origin`, date réelle et date de prise en charge.

## Technical Context

**Language/Version**: Go (module existant), `CGO_ENABLED=0`

**Primary Dependencies**: aucune nouvelle (godbus, cobra, modernc sqlite déjà présents)

**Storage**: SQLite, migration 14 (tables `phone_sent`, `phone_seen`, colonne `inbox.imported`,
vues recréées, déclencheurs)

**Testing**: `go test` (paquet `main`), `fakePhone` et téléphone simulé avec dossier « envoyés »,
horloge de test

**Target Platform**: Linux (BlueZ/obexd), macOS pour tout sauf le Bluetooth réel

**Project Type**: CLI + serveur local (paquet unique à la racine)

**Performance Goals**: import de 5 000 SMS en une seule exécution. La lecture des textes (un transfert
OBEX par SMS) est le coût dominant. Une relance sur un téléphone inchangé ne télécharge rien.

**Constraints**: lecture seule sur le téléphone. Aucune action extérieure à l'import. Les mesures
d'envoi de bsms sont inchangées. `queue history` sans option garde exactement sa sortie.

**Scale/Scope**: quelques milliers à dizaines de milliers de SMS par téléphone

## Constitution Check

| Principe | Vérification | État |
|---|---|---|
| I. Local et Bluetooth | MAP via obexd uniquement, aucun port | ✅ |
| II. Données protégées | événements `history_imported`, `phone_sent` et `phone_sent_late` sans numéro ni texte. Les STOP sont listés dans le résumé de la commande lancée par l'utilisateur, jamais dans les journaux | ✅ |
| III. Envoi sûr | un SMS du téléphone n'est jamais envoyé, rejoué ni relancé : table distincte, hors file | ✅ |
| IV. Tests sans effet réel | téléphone simulé et `fakePhone` avec dossier « envoyés » ; données fictives | ✅ |
| V. CLI simple et stable | `import phone` : codes 0/1/2. `--since` a le format de `inbox fetch`. `queue history` est inchangé par défaut. Messages en français | ✅ |
| VI. Envoi dès que possible | la relève des envoyés ne passe pas avant un envoi : même verrou de transfert que les reçus | ✅ |
| Migrations versionnées | migration 14, sans perte, vues recréées | ✅ |
| README dans le même changement | réception, import, historique, événements, métriques, skill | ✅ prévu |

Re-check après Phase 1 : inchangé.

## Project Structure

### Documentation (this feature)

```text
specs/032-phone-sms-history/
├── spec.md, plan.md, research.md, data-model.md, quickstart.md, tasks.md
├── contracts/cli.md
└── checklists/requirements.md
```

### Source Code (repository root)

```text
phone.go            # session.Sent, sentEntry
obex.go             # mapSession.Sent, dossier courant (remplace inInbox)
demo_phone.go       # boîte « envoyés » simulée, alimentée par Send
phone_sent.go       # NOUVEAU : phoneSentMigration, saveSent, rapprochement, historique téléphone
import_phone.go     # NOUVEAU : commande import phone (lots, progression, STOP, history_imported)
inbox_fetch.go      # fetcher.run : relève des envoyés (direct / rattrapés)
inbox.go            # saveReceived(…, imported) : lu, silencieux
store.go            # migrations += phoneSentMigration ; queuedSMS.Origin/TakenAt
report.go           # vues recréées (dans la migration 14)
metrics.go          # bsms_phone_sent_total ; reçus importés exclus
queue_cli.go        # history --origin
cli.go              # commande import
journal.go          # 3 événements ; journal_test.go : compte
openapi.json        # enum des événements
README.md, skills/bsms/SKILL.md
*_test.go           # phone_sent_test.go, import_phone_test.go, tests existants ajustés
```

**Structure Decision**: paquet unique existant, deux fichiers nouveaux (`phone_sent.go`,
`import_phone.go`) plus leurs tests.

## Complexity Tracking

| Écart | Pourquoi | Alternative plus simple rejetée |
|---|---|---|
| Table `phone_sent` distincte de `sms` | `sms` impose une file, une échéance et 1 à 3 parties. Ses déclencheurs alimentent les mesures d'envoi de bsms (FR-011). Assouplir ses contraintes demande de reconstruire la table et toutes ses vues | Ranger dans `sms` avec `origin` : reconstruction de la table, risque de renvoi ou de rejeu, mesures faussées |
