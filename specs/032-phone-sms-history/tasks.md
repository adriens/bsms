# Tasks: Historique SMS du téléphone (import et synchro des envoyés)

**Input**: `specs/032-phone-sms-history/` (plan.md, spec.md, research.md, data-model.md, contracts/cli.md, quickstart.md)

**Tests**: demandés par la spec (Independent Test de chaque récit, SC-001 à SC-004).

## Phase 1: Setup

- [X] T001 Vérifier la branche `032-phone-sms-history` et la suite verte de départ (`go vet ./...`)

## Phase 2: Foundational (bloque tous les récits)

- [X] T002 `sentEntry` (poignée, destinataires, date, type) et méthode `Sent(ctx, since, until, max)` de l'interface `session` dans phone.go (research R1, R8)
- [X] T003 `mapSession` : dossier courant (`folder`) à la place de `inInbox`, `SetFolder` absolu, `Sent` avec `recipient-address`/`recipient`, même tri et mêmes erreurs qu'`Inbox`, dans obex.go (research R1)
- [X] T004 [P] Boîte « envoyés » du téléphone simulé : `simSession.Sent` et `Message` qui lit aussi cette boîte, `Send` accepté qui y range le SMS, helper `sendFromPhone` pour les tests, dans demo_phone.go
- [X] T005 [P] `fakePhone` des tests : boîte « envoyés » et `f.sent(number, at, text)` (multi-destinataires, MMS) dans le fichier de test qui le définit
- [X] T006 Migration 14 `phoneSentMigration` dans le nouveau phone_sent.go, ajoutée à `migrations` dans store.go :
  - tables `phone_sent` (data-model.md PhoneSent.number, .text, .encoding, .segments, .sent_at, .taken_at, .imported) et `phone_seen` (data-model.md PhoneSeen.handle, .number, .phone_sent_id, .sms_id UNIQUE) avec leurs index ;
  - colonne `inbox.imported` (data-model.md Inbox.imported) ;
  - déclencheurs `inbox_received_total` recréé et `phone_sent_total` ;
  - vues `fact_message`, `dim_correspondent` et `agg_message_minute` recréées (research R9, R10)
- [X] T007 Rangement d'un envoyé dans phone_sent.go : `saveSent(tx, device, entry, number, text, imported)` → `matched` / `saved` / `skipped`. Il suit l'ordre :
  - normalisation `country` ;
  - rapprochement selon la règle de data-model.md (Rapprochement), avec `sms` en état `sent`/`unknown` à 10 minutes ou moins, non déjà rapproché, le plus proche retenu ;
  - sinon insertion `phone_sent` ;
  - trace `phone_seen` dans tous les cas (research R3, R8)
- [X] T008 Tests de fondation dans phone_sent_test.go :
  - migration depuis le schéma 13 : données gardées, `about` affiche « schéma 14 » ;
  - rapprochement : une seule fois, le plus proche, au-delà de 10 minutes, `unknown` ;
  - un SMS à deux destinataires donne deux lignes ;
  - MMS ou texte vide : SMS ignoré ;
  - un SMS de plus de 3 parties est gardé entier ;
  - `bsms_sms_finished_total` est inchangé

## Phase 3: User Story 1 — Importer tout l'historique (P1) 🎯 MVP

**Independent test**: téléphone simulé avec 300 reçus et 200 envoyés sur 3 ans, dont 20 envoyés par bsms. Attendu : 300 reçus et 200 envoyés dans `fact_message`, un seul `history_imported`. Relancer ajoute 0 SMS.

- [X] T009 [US1] `saveReceived` en mode importé dans inbox.go (research R4) :
  - `imported = 1`, `read_at` = maintenant ;
  - ni `sms_received`, ni `meshRoute`, ni `inbox.file` ;
  - STOP marqué (`stop_request`) mais non appliqué (data-model.md Inbox.imported).

  Les appels existants restent inchangés.
- [X] T010 [US1] Cœur de l'import dans le nouveau import_phone.go (research R5, R6) :
  - parcours par pages de 100, du plus récent à `--since`, d'abord les reçus puis les envoyés ;
  - une transaction par lot ;
  - poignées déjà tracées (`inbox_seen`, `phone_seen`) sautées sans téléchargement ;
  - compteurs et liste des STOP (data-model.md Import) ;
  - arrêt propre sur annulation ou coupure, lots faits conservés.
- [X] T011 [US1] Commande `bsms import phone` dans import_phone.go, branchée dans cli.go (contracts/cli.md) :
  - `--since all|<durée>`, code 2 si invalide ;
  - `--device` ;
  - refus si `serve` tourne ou sur une base de démo (code 1) ;
  - progression sur la sortie d'erreur ;
  - résumé humain avec les STOP, ou JSON ;
  - événement `history_imported`
- [X] T012 [US1] Événement `history_imported` (info) dans journal.go, compte dans journal_test.go, enum d'openapi.json
- [X] T013 [US1] Tests dans import_phone_test.go :
  - scénario Independent test ;
  - silence : aucun `sms_received`, aucune ligne `inbox.file`, aucun mesh, reçus lus ;
  - STOP listés et non appliqués ;
  - reprise après coupure, sans trou ni doublon ;
  - `--since 100d` ;
  - codes 1 (serve, démo) et 2 ;
  - sortie JSON ;
  - `bsms_inbox_received_total` inchangé par l'import

## Phase 4: User Story 2 — Synchro continue des envoyés (P2)

**Independent test**: `serve` tourne, un SMS tapé sur le téléphone simulé apparaît après une relève, avec un `phone_sent`. Un SMS envoyé par bsms n'apparaît pas en double.

- [X] T014 [US2] `fetcher.run` dans inbox_fetch.go : relève du dossier « envoyés » après les reçus (research R7) :
  - plancher `inbox.since` puis dernier `phone_seen.sent_at` ;
  - bornes 200 / 60 s partagées, avec `StoppedEarly` ;
  - même verrou de transfert ;
  - `late` selon `inbox.live_window` ;
  - événement `phone_sent` par SMS récent, récapitulatif `phone_sent_late` en fin de relève ;
  - compteurs dans `fetchResult`
- [X] T015 [US2] Événements `phone_sent` et `phone_sent_late` dans journal.go, compte dans journal_test.go, enum d'openapi.json
- [X] T016 [US2] Sortie de `inbox fetch` (humain et JSON) avec les envoyés relevés, dans inbox_fetch_cli.go (contracts/cli.md)
- [X] T017 [US2] Métrique `bsms_phone_sent_total` dans metrics.go (research R10)
- [X] T018 [US2] Tests dans phone_sent_test.go :
  - un SMS en direct donne un `phone_sent` ;
  - rattrapage après un arrêt d'une nuit ;
  - au-delà de la fenêtre, un seul `phone_sent_late` ;
  - un SMS bsms est rapproché ;
  - la synchro ne remonte pas avant `inbox.since` ;
  - rien quand `inbox.enabled` est faux ;
  - `/metrics` donne le bon compte

## Phase 5: User Story 3 — Origine et dates dans les rapports (P3)

**Independent test**: `queue history --origin all --json` et `fact_message` donnent l'origine et les deux dates des envoyés bsms et téléphone.

- [X] T019 [US3] `queuedSMS.Origin` et `TakenAt`, et historique téléphone `st.phoneHistory(limit)` avec fusion triée pour `all`, dans store.go et phone_sent.go (data-model.md PhoneSent.sent_at, .taken_at)
- [X] T020 [US3] `queue history --origin bsms|phone|all` dans queue_cli.go (contracts/cli.md) :
  - code 2 si la valeur est invalide ;
  - colonne `origine` en mode humain ;
  - défaut `bsms` à la sortie strictement inchangée
- [X] T021 [US3] Tests dans phone_sent_test.go :
  - `--origin` pour chaque valeur ;
  - JSON avec `origin` et `taken_at` ;
  - colonnes `sender`, `taken_utc` et `imported` de `fact_message` ;
  - `dim_correspondent` contient le numéro d'un SMS envoyé seulement depuis le téléphone

## Phase 6: Polish

- [X] T022 [P] README.md : import de l'historique, synchro des envoyés, `queue history --origin`, catalogue des événements, métriques, vues de reporting. Mettre aussi à jour skills/bsms/SKILL.md
- [ ] T023 [P] `about` : nombre d'envoyés du téléphone si non nul, dans about_snapshot.go et about_render.go (optionnel ; ne le faire que si c'est trivial) — non retenu dans la 032 : `queue history --origin` et `/metrics` suffisent
- [X] T024 gofmt, go vet, suite complète (`TMPDIR=~/.cache/b28/tmp go test -count=1 .`), puis le quickstart en mode démo

## Dependencies

- Setup (T001) → Foundational (T002 → T003, avec T004 et T005 en parallèle ; puis T006 → T007 → T008).
- Ensuite US1 (T009 → T010 → T011 → T012 → T013).
- US2 (T014 → T017 → T018) dépend seulement de la fondation, pas d'US1.
- US3 (T019 → T021) dépend seulement de la fondation.
- T022 avance en parallèle, à finaliser après les récits.

## Parallel Example

- Fondation : T004 (demo_phone.go) en parallèle de T005 (faux téléphone des tests).
- Après la fondation : US2 (inbox_fetch.go) et US3 (queue_cli.go) touchent des fichiers distincts.
  T012 et T015 touchent tous deux journal.go, donc à faire l'un après l'autre.

## Implementation Strategy

- MVP = fondation + US1 : l'historique complet est disponible pour le reporting.
- US2 garde l'historique à jour au fil de l'eau.
- US3 expose l'origine et les dates dans l'historique de la CLI. Les vues de reporting les portent déjà dès la migration 14.
