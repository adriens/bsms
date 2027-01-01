# Tasks: `bsms compat`, un retour de compatibilité pré-rempli

**Input**: Design documents from `specs/017-compat-report/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/cli.md, quickstart.md

**Tests**: demandés par le principe IV ; les SC-003 à SC-005 sont vérifiés automatiquement.
Les tests n'utilisent que `fakePhone` et des données fictives (+6870000xx, prénom « Alice »),
jamais un vrai téléphone, le vrai Bluetooth ou le vrai réseau. `Send` et `Message` ne doivent
jamais être appelés.

## Format: `[ID] [P?] [Story] Description`

---

## Phase 1: Setup

- [ ] T001 Vérifier la base de départ : `task lint test` au vert sur la branche `017-compat-report`

---

## Phase 2: Foundational (bloquant)

- [ ] T002 about_snapshot.go et obex.go : ajouter `Modalias string`, `Class uint32` et `UUIDs []string` à `btDevice`, lus dans `org.bluez.Device1` par `mapDevices`, sans changer `about` (research.md R1)
- [ ] T003 [P] compat_vendor.go : fonctions `vendorFromModalias` (source `bluetooth:` seulement), `brandOf` (table bornée et identifiants non déterminants), `deviceType(class)`, `profileNames(uuids)` (ordre stable, « +N autres ») et `scrubAddresses(msg)` (adresses MAC et `dev_XX_…`) (research.md R2, R3, R4 ; data-model.md `compatFacts.vendor_id`, `compatFacts.brand`, `compatFacts.device_type`, `compatFacts.profiles`)
- [ ] T004 [P] compat_vendor_test.go : tests par table de T003 : 0x0075 Samsung, 0x000F et 0x00E0 non déterminants, `usb:` ignoré, classe 0x5a020c smartphone, profils nommés et comptés, adresses retirées des chemins D-Bus
- [ ] T005 cli_test.go : étendre `fakePhone` : `bluetoothInfo` configurable (Modalias, Class, UUIDs, batterie, nom), `Inbox` compté, et échec du test si `Send` ou `Message` est appelé

---

## Phase 3: User Story 1 - Produire un retour de compatibilité en une commande (Priority: P1) 🎯 MVP

**Goal**: `bsms compat` vérifie, relève, pose ses questions, affiche le rapport et le lien.

**Independent Test**: avec `fakePhone` joignable et deux réponses saisies, le rapport et le lien
contiennent les informations relevées et les réponses (quickstart.md scénarios 1 et 2).

### Tests (US1)

- [ ] T006 [P] [US1] compat_test.go : téléphone joignable : trois vérifications OK, marque Samsung, profils, nombre d'entrées de la réception, et lien avec `marque`, `modele`, `android`, `devices=Oui`, `check=OK`, `bsms`, `bluez`, `distribution` et `rapport` ; `envoi` et `reglage` absents ; aucun `Send` ni `Message`
- [ ] T007 [P] [US1] compat_test.go : questions : « Galaxy S23 » proposé par défaut et validé par Entrée ; marque demandée seulement si elle n'est pas déduite ; réponse longue ou contenant des caractères de contrôle nettoyée et limitée à 80 caractères

### Implementation (US1)

- [ ] T008 [US1] compat.go : types `compatReport`, `compatCheck`, `compatFacts` et `compatAnswers` avec leurs balises JSON (data-model.md `compatReport.checks`, `compatReport.facts`, `compatReport.answers`, `compatReport.link`, `compatCheck.result`, `compatCheck.count`, `compatCheck.more`)
- [ ] T009 [US1] compat.go : vérifications `devices`, puis `check` (`openSession` et `Folders`), puis `inbox` (`Inbox` avec un plafond de 100), chacune avec son contexte ; `untested` en cascade (research.md R4 ; data-model.md `compatCheck.name`, `compatCheck.reason`)
- [ ] T010 [US1] compat.go : relevé des informations via `bluetoothInfo`, T003, `currentBuild`, `bluezVersion`, `readSystem().Distro` et `XDG_CURRENT_DESKTOP`/`DESKTOP_SESSION` (research.md R1 ; data-model.md `compatFacts.folders`, `compatFacts.battery`, `compatFacts.bsms`, `compatFacts.bluez`, `compatFacts.distro`, `compatFacts.desktop`)
- [ ] T011 [US1] compat.go : questions avec `prompter` sur la sortie d'erreur, options `--brand`, `--model` et `--android` ; abandon par Ctrl+C ou fin d'entrée sans erreur (research.md R6 ; data-model.md `compatAnswers.brand`, `compatAnswers.model`, `compatAnswers.android`)
- [ ] T012 [US1] compat.go : construction du lien (titre, ids du formulaire, `rapport` en texte) avec `net/url`, et rendu texte selon contracts/cli.md, rappel `bsms send` compris (research.md R7 ; FR-014)
- [ ] T013 [US1] cli.go : enregistrer `newCompatCmd(a)` dans l'arbre des commandes
- [ ] T014 [P] [US1] .github/ISSUE_TEMPLATE/compatibilite.yml : champ facultatif `rapport` (textarea, `render: text`) avant `details` (contracts/cli.md « Gabarit d'issue »)

**Checkpoint**: MVP utilisable.

---

## Phase 4: User Story 2 - Un retour utile même quand ça ne marche pas (Priority: P1)

**Goal**: les échecs sont signalés avec leur raison, et le rapport et le lien sont toujours
produits.

**Independent Test**: `fakePhone` avec `openErr` : check en Échec, code 0, lien présent
(quickstart.md scénarios 3 à 5).

- [ ] T015 [P] [US2] compat_test.go : ouverture refusée : `check` en Échec avec une raison sans adresse et le conseil « Accès aux messages », `inbox` Non testé, code 0 ; aucun téléphone : devices Non et les autres Non testé ; BlueZ absent (`devicesErr`) : rapport produit
- [ ] T016 [P] [US2] compat_test.go : plusieurs téléphones : hors terminal, code 2 ; en terminal simulé, choix « 2 » dans la liste
- [ ] T017 [US2] compat.go : choix du téléphone (`--device`, unique, liste numérotée en terminal, `usagef` sinon), conseil sur l'échec de session et `scrubAddresses` appliqué à chaque raison (research.md R4, R5)
- [ ] T018 [US2] compat.go : `details` = raisons des échecs ; troncature du lien à 8 000 caractères, `details` puis `rapport` (research.md R7 ; FR-010), avec un test dans compat_test.go (quickstart.md scénario 8)

---

## Phase 5: User Story 3 - Confidentialité garantie (Priority: P1)

**Goal**: rien de personnel dans le texte, le JSON ni le lien ; refus en mode démo.

**Independent Test**: nom « Téléphone de Alice » remplacé par « Pixel 8a » ; la réception
contient des SMS fictifs ; aucune donnée fictive ne ressort (quickstart.md scénarios 2 et 7).

- [ ] T019 [P] [US3] compat_test.go : ni adresse, ni « Alice », ni +6870000xx, ni texte de SMS, ni nom d'utilisateur ou de machine (via `probes`) dans la sortie texte, le JSON et le lien décodé
- [ ] T020 [P] [US3] compat_test.go : base de démo (`BSMS_DB` marquée démo) → `errDemoStore`, code 1, aucune session ouverte
- [ ] T021 [US3] compat.go : refus démo via `withExistingStore` et `a.demoSeen`, ou `simPhone` (research.md R8 ; FR-012)

---

## Phase 6: User Story 4 - Sans questions, pour les scripts (Priority: P2)

**Goal**: mode non interactif et `--json`.

**Independent Test**: `bsms compat --model "Pixel 8a" --android "Android 15" --json </dev/null`
produit un objet valide sans question (quickstart.md scénario 6).

- [ ] T022 [P] [US4] compat_test.go : hors terminal, aucune question (la sortie d'erreur ne contient pas de question) ; `--json` produit un unique objet valide décodé en `compatReport` ; les champs vides restent vides dans le lien
- [ ] T023 [US4] compat.go : sortie `--json` (`printJSON`) et prise en compte de `interactive` (FR-005, FR-009)

---

## Phase 7: Polish & Cross-Cutting

- [ ] T024 [P] compat.go : aide (`Short`, `Long`, `Example`) : sans envoi ni réseau, lien seulement affiché (FR-013, contracts/cli.md)
- [ ] T025 [P] README.md : section `bsms compat` (FR-013)
- [ ] T026 [P] COMPATIBILITE.md : section « Contribuer » qui recommande `bsms compat` (FR-013)
- [ ] T027 `task lint test`, `go test -race ./...` et `CGO_ENABLED=0 go build` au vert ; compilations séquentielles si la mémoire manque
- [ ] T028 Dérouler quickstart.md (scénarios automatisés) et relire un lien produit avec des données fictives

---

## Dependencies & Execution Order

- L'ordre des phases est Phase 1 → Phase 2 → US1 (MVP) → US2 → US3 → US4 → Polish.
- T002 doit précéder T005 et T010. T003 et T004 doivent précéder T010.
- Dans US1, les tests T006 et T007 passent avant T008–T013. L'ordre est T008 → T009 → T010 → T011 → T012 → T013.
- US2, US3 et US4 réutilisent le flux de US1. compat.go est modifié séquentiellement (T008–T013, T017, T018, T021, T023, T024).
- compat_test.go reçoit des cas distincts : les tâches de test [P] peuvent être écrites ensemble.

## Parallel Example: User Story 1

```text
T003 et T004 (compat_vendor*.go) en parallèle de T002 (obex.go) ;
puis T006, T007 (compat_test.go) et T014 (gabarit d'issue) ensemble.
```

## Implementation Strategy

1. MVP (phases 1 à 3) : `bsms compat` fonctionne de bout en bout avec un téléphone joignable.
2. US2 : robustesse face aux échecs, avec un lien toujours produit.
3. US3 : confidentialité et refus en mode démo, puis US4 pour les scripts.
4. Polish : documentation et suite complète. Ensuite : PR, puis release v0.21.0 après un « go ».
