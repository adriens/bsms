# Tasks: Fiche contact enrichie (identifiant client, e-mail, opt-out…)

**Input**: Design documents from `specs/012-contact-fields/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/cli.md, contracts/http.md, quickstart.md

**Tests**: demandés (principe IV, SC-001/SC-002/SC-004 vérifiés automatiquement) ; bases
temporaires, horloge `st.now` injectée, `fakePhone`, `httptest`, données fictives uniquement
(+6870000xx, `example.nc`, `CRM-0001`), jamais de vrai téléphone.

## Format: `[ID] [P?] [Story] Description`

---

## Phase 1: Setup

- [ ] T001 Vérifier la base de départ : `task lint test` au vert sur la branche `012-contact-fields`

---

## Phase 2: Foundational (bloquant)

**Purpose**: schéma, type `contact` et nom affiché, dont dépendent toutes les histoires.

- [ ] T002 Ajouter la migration 4 dans `migrations` de store.go : renommage `contact.name` → `display_name`, colonnes et contraintes `CHECK` de data-model.md (`Contact.first_name`, `Contact.last_name`, `Contact.client_id`, `Contact.email`, `Contact.organization`, `Contact.title`, `Contact.birthday`, `Contact.language`, `Contact.sms_opt_out`, `Contact.sms_opt_out_at`), index `contact_client_id` (unique partiel) et `contact_opt_out`, colonne `SMS en file.ignore_opt_out` de data-model.md (research.md R1)
- [ ] T003 Étendre `contact` (nouveaux champs, JSON `display_name`, `name` miroir, `label` calculé, `sms_opt_out` booléen, `sms_opt_out_at` instant), `contactColumns` et `scanContact` dans contacts.go ; remplacer l'usage de `name` dans les requêtes SQL existantes de contacts.go et vcard.go par `display_name`
- [ ] T004 Réécrire `contact.label()` selon la règle « Nom affiché » de data-model.md (`display_name` → « Prénom Nom » sans espace en trop → alias) et faire porter ce libellé par `contactRecipient` (Name nul s'il se réduit à l'alias) dans contacts.go (research.md R3)
- [ ] T005 Ajouter `ignore_opt_out` à `queuedSMS` et `smsColumns`, et un paramètre de dérogation à `insertSMS`, `enqueueAll` et `enqueueMessage` (valeur 0 partout pour l'instant) dans store.go ; `replay` insère toujours 0 (research.md R6)
- [ ] T006 Tests fondation dans store_test.go et contacts_test.go : base au schéma 3 avec un contact nommé → après ouverture, `display_name` identique, nouveaux champs `NULL`, `sms_opt_out = 0`, version 4 ; `label()` dans les trois cas ; JSON d'un contact contient `display_name` et `name` égaux

**Checkpoint**: `task lint test` au vert ; tout le comportement existant est inchangé.

---

## Phase 3: User Story 4 - Conserver ses contacts et scripts existants (Priority: P1)

**Goal**: les anciens contacts, options et clés JSON fonctionnent après la mise à jour.

**Independent Test**: base de la version précédente → `contact show --json` identique hormis les nouveaux champs ; `--name` modifie le nom affiché.

- [ ] T007 [US4] Ajouter `--display-name` à `contact add` et `contact edit`, garder `--name` comme synonyme masqué (même champ ; les deux ensemble → erreur d'usage), mettre à jour `Short`/`Example` et le message « rien à modifier » dans contacts_cli.go (research.md R4, contracts/cli.md)
- [ ] T008 [P] [US4] Tests dans contacts_cli_test.go : `--name` et `--display-name` équivalents, les deux ensemble → code 2, `--name ""` efface, sortie JSON avec `name` et `display_name`

**Checkpoint**: SC-001 et SC-005 vérifiés.

---

## Phase 4: User Story 1 - Relier un contact à sa fiche CRM (Priority: P1) 🎯 MVP

**Goal**: identifiant client unique, visible et recherchable.

**Independent Test**: `contact add … --client-id CRM-0001`, `contact show --client-id CRM-0001`, doublon refusé, effacement libère l'identifiant.

- [ ] T009 [US1] Ajouter `validClientID` (règle Go de data-model.md `Contact.client_id`), le champ `ClientID` à `contactInput.prepare`, `addContact` et `updateContact`, et transformer la violation de l'index `contact_client_id` en erreur « identifiant client déjà utilisé par <alias> » (code 1) dans contacts.go
- [ ] T010 [US1] Ajouter `findContactByClientID` (correspondance exacte) dans contacts.go et `--client-id` à `contact show` (alias et `--client-id` exclusifs, introuvable → code 1) dans contacts_cli.go (research.md R7, contracts/cli.md)
- [ ] T011 [US1] Ajouter `--client-id` à `contact add`/`edit` et la ligne « identifiant client » à `contactFields` dans contacts_cli.go
- [ ] T012 [US1] Élargir le filtre de `listContacts` à prénom, nom de famille, organisation et identifiant client dans contacts.go (FR-015)
- [ ] T013 [P] [US1] Tests dans contacts_test.go et contacts_cli_test.go : ajout, recherche exacte (casse distincte), doublon refusé avec l'alias, effacement puis réutilisation, `list crm-0`, écriture SQL directe d'un doublon refusée par l'index

**Checkpoint**: US1 livrable seule (MVP).

---

## Phase 5: User Story 2 - Respecter le refus des SMS (Priority: P1)

**Goal**: aucun SMS vers un contact qui refuse, sauf dérogation explicite ; SMS déjà en file annulés avant envoi.

**Independent Test**: refus posé → envoi par alias et par numéro refusé, groupe sans ce membre, SMS en file annulé à la passe suivante, dérogation acceptée.

- [ ] T014 [US2] Ajouter `--sms-opt-out` (booléen) à `contact add`/`edit` et la pose/levée datée dans `addContact`/`updateContact` selon les transitions du refus de data-model.md (`Contact.sms_opt_out`, `Contact.sms_opt_out_at`), ligne « refus des SMS » dans `contactFields` et colonne « refus » dans `contact list` (contacts.go, contacts_cli.go ; research.md R8)
- [ ] T015 [US2] Ajouter `optOutError` (message de contracts/cli.md avec libellé, date et commandes de levée/dérogation, code 1) et `numberOptedOut(q, number)` (règle « Numéro en refus » de data-model.md) dans contacts.go
- [ ] T016 [US2] Faire renvoyer à `resolve` les membres exclus pour refus (erreur si tous exclus, inclus si dérogation) et refuser un contact seul en refus, dans contacts.go (FR-009, FR-010)
- [ ] T017 [US2] Dans cli.go : `prepareRecipients` contrôle un numéro en refus via la base **si elle existe déjà** (sans la créer, research.md R5) ; option `--ignore-opt-out` sur `send` (avertissement sur stderr, transmise à `enqueueAll`) ; exclus affichés dans la confirmation de groupe, le récapitulatif, `--dry-run` et le JSON (`excluded`) (contracts/cli.md)
- [ ] T018 [US2] Ajouter `cancelOptedOut()` (pending, numéro en refus, `ignore_opt_out = 0` → `cancelled`, `last_error` « refus des SMS du destinataire ») et la condition d'exclusion dans `claimNext` décrite dans data-model.md (`SMS en file.ignore_opt_out`) dans store.go
- [ ] T019 [US2] Appeler `cancelOptedOut` dans la passe de queue.go avant chaque réservation (même endroit que `expireDue`), même téléphone injoignable, et journaliser les annulations comme les autres changements d'état, sans numéro ni alias (research.md R10)
- [ ] T020 [US2] Dans api.go : champ `ignoreOptOut` de la requête, entrée en refus → 400 `{"message": "destinataire en refus des SMS : <entrée>", "data": {"phoneNumber": …}}`, exclus des groupes ignorés, tous exclus → 400 ; décrire `ignoreOptOut` et le cas 400 dans openapi.json (contracts/http.md)
- [ ] T021 [P] [US2] Tests dans contacts_test.go et cli_test.go : envoi par alias et par numéro refusé (code 1, rien en file), groupe avec exclus (texte, `--dry-run`, JSON), groupe tout exclu, `--ignore-opt-out` met en file avec `ignore_opt_out: true`, envoi direct par numéro sans base existante ne crée pas la base, pose/levée et conservation de la date
- [ ] T022 [P] [US2] Tests dans queue_test.go et store_test.go avec `fakePhone` : SMS en file puis refus → `cancelled` sans appel à `Send`, SMS avec dérogation envoyé, `claimNext` ne réserve jamais un SMS en refus, `replay` sans dérogation, journal sans numéro
- [ ] T023 [P] [US2] Tests dans api_test.go : 400 pour alias et numéro en refus, 202 avec `ignoreOptOut`, groupe avec exclus, état et `error` d'un SMS annulé pour refus dans `GET /messages/{id}`

**Checkpoint**: SC-002 vérifié ; US2 indépendante de US1.

---

## Phase 6: User Story 3 - Compléter la fiche d'un contact (Priority: P2)

**Goal**: prénom, nom, e-mail, organisation, fonction, anniversaire et langue saisis, validés et affichés.

**Independent Test**: ajouter un contact complet, vérifier `show` et le nom affiché, effacer un champ, valeur invalide refusée.

- [ ] T024 [US3] Ajouter les validateurs et normalisations Go de data-model.md pour `Contact.email`, `Contact.birthday` (en plus : pas dans le futur, exemple de format dans le message), `Contact.language`, `Contact.first_name`, `Contact.last_name`, `Contact.organization`, `Contact.title`, et les brancher dans `contactInput.prepare`, `addContact`, `updateContact` dans contacts.go (research.md R2)
- [ ] T025 [US3] Ajouter `--first-name`, `--last-name`, `--email`, `--organization`, `--title`, `--birthday`, `--language` à `contact add`/`edit` (`""` efface) et les lignes correspondantes à `contactFields` (seuls les champs renseignés) dans contacts_cli.go (contracts/cli.md)
- [ ] T026 [US3] Ajouter à `contactWizard` les questions de research.md R11 (prénom, nom, nom affiché avec proposition calculée, e-mail, identifiant client, « Autres champs ? » puis organisation, fonction, anniversaire, langue) et le récapitulatif complet dans wizard.go
- [ ] T027 [P] [US3] Tests dans contacts_test.go, contacts_cli_test.go (assistant inclus) : formats valides et invalides de chaque champ (code 2, rien écrit), normalisation e-mail et langue, `--02-29` accepté, date future refusée, écriture SQL directe invalide refusée par chaque `CHECK`, assistant avec et sans « autres champs »

**Checkpoint**: SC-004 vérifié.

---

## Phase 7: User Story 5 - Importer les nouveaux champs depuis un vCard (Priority: P3)

**Goal**: N, EMAIL, ORG, TITLE, BDAY repris à l'import.

**Independent Test**: import d'un vCard fictif complet, champs présents ; champ invalide ignoré avec note ; `--replace` conserve client_id et refus.

- [ ] T028 [US5] Étendre `vcard` et `parseVCards` (N séparé en prénom/nom, EMAIL préféré sinon premier, ORG premier composant, TITLE, BDAY aux formats de research.md R9) dans vcard.go
- [ ] T029 [US5] Dans `planImport`/`importContacts` de vcard.go : valider chaque champ avec les validateurs de T024 (invalide → ignoré + note), `display_name` = FN seulement s'il diffère de « Prénom Nom », `--replace` ne met à jour que les champs issus du vCard (research.md R9)
- [ ] T030 [P] [US5] Tests dans vcard_test.go : vCard 2.1/3.0/4.0 fictifs avec tous les champs, plusieurs EMAIL avec préféré, BDAY `--1231` et invalide, FN redondant non stocké, `--replace` conserve `client_id`, langue, refus, note et groupes

---

## Phase 8: Polish & Cross-Cutting Concerns

- [ ] T031 [P] Mettre à jour README.md : nouveaux champs et options, nom affiché calculé, `contact show --client-id`, refus des SMS (envoi, groupes, file, `--ignore-opt-out`, `ignoreOptOut` de l'API), import vCard enrichi ; exemples fictifs uniquement
- [ ] T032 [P] Vérifier qu'aucun nouveau champ n'apparaît dans les journaux (`serve`, `--verbose`, `queue poll`) : test dans serve_test.go qui crée un contact complet, envoie et cherche `CRM-`, `@example` et le nom dans le journal capturé
- [ ] T033 Dérouler quickstart.md sur une base temporaire (migration depuis le binaire brew 0.13, validations, refus, API, import) et corriger les écarts
- [ ] T034 `task lint test build` au vert, puis cocher les tâches dans specs/012-contact-fields/tasks.md

---

## Dependencies & Execution Order

### Phase Dependencies

- Setup (T001) → Foundational (T002–T006) → histoires → Polish.
- US4 (T007–T008) en premier : elle fixe les options de nom utilisées partout ensuite.
- US1, US2, US3 indépendantes entre elles après Foundational ; elles touchent les mêmes fichiers (contacts.go, contacts_cli.go), donc en séquence pour un seul développeur.
- US5 dépend des validateurs de US3 (T024).

### Within Each User Story

- Modèle/validation (contacts.go) → CLI (contacts_cli.go, cli.go) → file/API → tests.

### Parallel Opportunities

- Les tâches de test marquées [P] d'une même histoire (T021, T022, T023) touchent des fichiers distincts.
- T031 et T032 en parallèle.

## Parallel Example: User Story 2

```text
Après T014–T020 :
  T021 tests contacts_test.go / cli_test.go
  T022 tests queue_test.go / store_test.go
  T023 tests api_test.go
```

## Implementation Strategy

### MVP First

Foundational + US4 + US1 : identifiant client utilisable, sans régression. Puis US2 (refus des
SMS, le plus important pour la sûreté), US3, US5, Polish. Une seule version publiée à la fin
(MINOR, compatible).

### Incremental Delivery

Un commit par phase, `task lint test` au vert à chaque checkpoint.
