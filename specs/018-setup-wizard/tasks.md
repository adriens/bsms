---
description: "Tâches de l'assistant d'installation bsms setup"
---

# Tasks: Assistant d'installation (`bsms setup`)

**Input**: `specs/018-setup-wizard/` (plan.md, spec.md, research.md, data-model.md, contracts/cli.md, quickstart.md)

**Tests**: demandés (constitution IV, SC-002, SC-005, SC-006) : écrits avant le code de chaque
histoire, avec le faux Bluetooth, sans aucun effet réel.

## Format : `[ID] [P?] [Story] Description`

## Phase 1 : Setup

- [X] T001 Créer `setup.go`, `setup_bluez.go`, `setup_test.go` (en-têtes de paquet `main`) et vérifier `go build ./...`

---

## Phase 2 : Fondations (bloquant)

- [X] T002 Définir dans `setup.go` les types de data-model.md : `setupCondition` (`id`, `title`, `result`, `hint` ; ordre des 9 ids et valeurs de `setupCondition.result`), `setupState` et `pairedDevice`, `nearbyDevice` (`nearbyDevice.Kind`, `nearbyDevice.Name`), `pairPrompts`, `setupReport` (`setupReport.device`, `setupReport.folders`, `setupReport.next`) et `setupError{report}` avec code 1
- [X] T003 Définir l'interface optionnelle `btSetup` dans `setup.go` (`setupState`, `powerOn`, `discover`, `pair`, `cancelPair`, `trust`, `connect`, `remove`) selon research R11, et le faux Bluetooth `fakeBT` (état scriptable, enregistrement des actions, événements de recherche, rappels d'agent) dans `setup_test.go`
- [X] T004 Implémenter `dbusPhone.setupState` dans `setup_bluez.go` : `NameHasOwner("org.bluez")`, obex via `probeBuses`, adaptateur, `Powered`, rfkill (`/sys/class/rfkill`, chemin remplaçable dans `probes`), appareils appairés (classe/icône téléphone, UUID MAP, `Trusted`, `Connected`), sur une connexion bus système **non tracée** (R6)
- [X] T005 Implémenter le moteur de conditions dans `setup.go` : évaluation dans l'ordre de data-model.md, arrêt à la première `missing`, suivantes `unchecked`, `connected` en `warn` non bloquant ; consignes de R4/R5 (lecture de `ID`/`ID_LIKE` d'os-release ajoutée à `probes`)
- [X] T006 Implémenter le rendu dans `setup.go` : lignes ✓/✗/·/! sur stdout, `--json` (`setupReport`), erreur JSON de `setupError` dans `output.go` selon le modèle de `deleteError`
- [X] T007 Enregistrer `newSetupCmd` dans `cli.go` : aucun argument, `--scan` (défaut 30s, ≤0 → code 2), annotation `stepTimeout`, `--device` non appairé → code 2, refus de la démo via `refuseDemo` (FR-018), détection interactif (`interactive`)
- [X] T008 Tests fondations dans `setup_test.go` : ordre des conditions, chaque condition manquante produit sa consigne et code 1 (SC-002), consignes obexd par distribution, rfkill soft/hard, `--scan 0` et argument → code 2, démo refusée, JSON valide

**Checkpoint** : `bsms setup` rapporte l'état (lecture seule) ; les histoires peuvent commencer.

---

## Phase 3 : User Story 1 – Appairer un nouveau téléphone sans bluetoothctl (P1) 🎯 MVP

**Goal** : rechercher, choisir, appairer avec le code dans le terminal, quel que soit le bureau.

**Independent Test** : faux Bluetooth sans appareil appairé → recherche, choix, code confirmé, appareil appairé/de confiance, agent retiré et recherche arrêtée.

### Tests (écrits d'abord)

- [X] T009 [US1] Tests dans `setup_test.go` : allumage de l'adaptateur (FR-004) ; liste numérotée téléphones puis « type inconnu », autres exclus, numéros stables (`nearbyDevice.Kind`) ; numéro tapé pendant la recherche ; rien trouvé → relancer/abandonner ; code confirmé « o »/« oui », refus, Ctrl+C → `cancelPair` (FR-008) ; recherche toujours arrêtée (SC-005) ; parcours identique avec et sans agent préexistant (SC-006) ; `--verbose` sans nom ni adresse voisine (SC-004)

### Implementation

- [X] T010 [P] [US1] `dbusPhone.powerOn` dans `setup_bluez.go` (Properties.Set `Powered`, erreur rfkill → consigne)
- [X] T011 [P] [US1] `dbusPhone.discover` dans `setup_bluez.go` : `SetDiscoveryFilter{Transport: bredr}`, `StartDiscovery`, InterfacesAdded/PropertiesChanged → canal de `nearbyDevice` filtrés (R2), arrêt et remise à zéro du filtre par contexte détaché de 3 s
- [X] T012 [US1] Agent `org.bluez.Agent1` dans `setup_bluez.go` : export sur la connexion non tracée, `RegisterAgent(KeyboardDisplay)` + `RequestDefaultAgent`, méthodes `RequestConfirmation`/`DisplayPasskey`/`DisplayPinCode`/`RequestPasskey`/`RequestPinCode`/`AuthorizeService` (seul l'appareil choisi)/`Cancel`/`Release` reliées à `pairPrompts`, `UnregisterAgent` en sortie (FR-007a, FR-007b)
- [X] T013 [US1] `dbusPhone.pair`/`cancelPair`/`trust`/`connect` dans `setup_bluez.go` (Pair ≤ 90 s, attente `ServicesResolved` ≤ 10 s, `Trusted`, `Connect` non bloquant) selon R3
- [X] T014 [US1] Parcours interactif dans `setup.go` : `powered` (allumage), `phone` (recherche et liste sur stderr avec `display.mac`, sélection qui mêle lignes tapées, événements et contexte, R7), appairage avec rappels `pairPrompts`, puis `trusted`/`connected`

**Checkpoint** : un téléphone neuf est appairé depuis le terminal.

---

## Phase 4 : User Story 2 – Vérifier et obtenir l'accès aux messages (P1)

**Goal** : test d'accès identique à `bsms check`, consigne d'autorisation, réessai, succès avec suite proposée.

**Independent Test** : faux téléphone refusant puis acceptant la session → consigne, Entrée, ✓ accès, dossiers et commandes suivantes affichés.

- [X] T015 [US2] Tests dans `setup_test.go` : MAP absent → consigne + proposition de suppression, suppression seulement après « o » (FR-010) ; accès refusé → consigne, Entrée → réessai ; succès : dossiers, `bsms send`/`bsms inbox`, ligne `bsms-serve` seulement si l'unité existe, `BSMS_DEVICE` si plusieurs téléphones compatibles (`setupReport.next`) ; aucune écriture base/journal
- [X] T016 [P] [US2] `dbusPhone.remove` dans `setup_bluez.go` (`Adapter1.RemoveDevice`)
- [X] T017 [US2] Condition `access` dans `setup.go` : `openSession` + `Folders` (FR-011), consigne partagée `compatAccessHint`, réessai après Entrée
- [X] T018 [US2] Résumé de succès dans `setup.go` (FR-012) : recherche de l'unité dans la liste R10 (remplaçable dans `probes`), `setupReport.next`, `setupReport.folders`

**Checkpoint** : US1 + US2 = installation complète depuis zéro.

---

## Phase 5 : User Story 3 – Reprendre une installation déjà faite ou partielle (P2)

**Goal** : réutiliser un téléphone déjà appairé, revérifier après chaque consigne.

**Independent Test** : faux Bluetooth avec un téléphone appairé non de confiance → pas de recherche, confiance posée, succès.

- [X] T019 [US3] Tests dans `setup_test.go` : un téléphone appairé → proposé par défaut (Entrée) ; plusieurs → liste + « appairer un nouveau » ; `--device` → pas de choix ; installation complète → succès sans aucune action ; condition corrigée puis Entrée → reprise au bon endroit ; « n », fin d'entrée → code 1 avec rapport
- [X] T020 [US3] Choix parmi les appairés et boucle de revérification (FR-002, FR-013) dans `setup.go`

---

## Phase 6 : User Story 4 – Diagnostic sans terminal (P3)

**Goal** : rapport sans question ni modification.

**Independent Test** : stdin non interactif → rapport, aucune action enregistrée par le faux, code 0/1.

- [X] T021 [US4] Tests dans `setup_test.go` : sans terminal, aucune action (`fakeBT` vide d'actions), test d'accès en lecture seule, `--json` complet, codes 0/1 (FR-014, FR-016)
- [X] T022 [US4] Mode non interactif dans `setup.go` : plusieurs téléphones compatibles sans `--device` → `phone` manquante avec consigne `--device`

---

## Phase 7 : Polish

- [X] T023 [P] README.md « Appairer le téléphone » : `bsms setup` recommandé, étapes manuelles gardées en alternative (FR-019), ligne dans le tableau des commandes
- [X] T024 [P] Aide de la commande (`Short`/`Long`/`Example`) dans `setup.go`, exemples fictifs
- [X] T025 `gofmt`, `go vet`, `go test ./...` (séquentiel) et `CGO_ENABLED=0 go build`
- [ ] T026 Validation manuelle selon quickstart.md (étapes 1, 2, 4, 6, 7 au minimum ; 3 et 5 si l'utilisateur accepte)

---

## Dependencies

- Phase 1 → Phase 2 → US1 et US2 (US2 utilisable seule pour un téléphone déjà appairé) → US3 → US4 → Polish.
- Dans une histoire : tests → `setup_bluez.go` [P] → `setup.go`.

## Parallel Examples

- US1 : T010 et T011 (fonctions distinctes, même fichier mais indépendantes) pendant que T009 s'écrit.
- US2 : T016 pendant T015.
- Polish : T023 et T024.

## Implementation Strategy

MVP = Phases 1-4 (appairage + accès) ; puis reprise (US3), diagnostic (US4), polish. Un commit par
phase, release v0.22.0 seulement sur « go ».
