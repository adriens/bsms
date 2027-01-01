---
description: "Tâches du setup guidé jusqu'au bout"
---

# Tasks: Setup guidé jusqu'au bout

**Input**: `specs/020-setup-guide/` (plan.md, spec.md, research.md, data-model.md, contracts/cli.md, quickstart.md)

**Tests**: demandés (constitution IV, SC-004) : écrits avant le code de chaque histoire, avec les
faux `btSetup`, `phone` et `session` existants, `isTTY` remplacé, un `HOME` temporaire, sans aucun
SMS réel ni téléphone contacté.

## Format : `[ID] [P?] [Story] Description`

## Phase 1 : Setup

- [X] T001 Relire `setup_test.go` (`TestSetupPhoneNumber`, `TestSetupCountry`, `TestSetupNextSteps`) et le faux téléphone utilisé par setup pour savoir comment simuler `phoneIdentity.number`, `Send` et `Inbox`/`Message` ; aucune modification

---

## Phase 2 : Fondations (bloquant)

- [X] T002 Scinder `writeSetup` dans `setup.go` en `writeSetup` (vérifications, avertissement optionnel, « Installation terminée. ») et `writeSetupNext` (suggestions, avec un drapeau qui omet `bsms send …`) ; `RunE` appelle les deux ; sortie hors terminal et JSON identiques (research.md R6)
- [X] T003 Vérifier que `TestSetupNextSteps`, `TestSetupCompleteOffTerminal` et les tests existants de setup passent sans changement d'attente (`go test -p 1 -count=1 -run Setup .`)

**Checkpoint** : la sortie finale a un point d'insertion pour le SMS de test.

---

## Phase 3 : User Story 1 – Le numéro du téléphone est enregistré (P1) 🎯 MVP

**Goal** : setup propose le numéro donné par le téléphone ou le fait taper, et l'enregistre dans `phone.number`.

**Independent Test** : faux téléphone qui donne un numéro fictif → Entrée → `phone.number` enregistré ; sans numéro → saisie invalide puis valide ; Entrée vide → avertissement.

### Tests (écrits d'abord)

- [X] T004 [US1] Étendre `TestSetupPhoneNumber` dans `setup_test.go` : numéro du téléphone proposé puis gardé (Entrée et « o ») et enregistré normalisé ; « n » puis saisie ; numéro du téléphone invalide → saisie directe ; saisie invalide puis valide (raison affichée) ; numéro local accepté avec `country` ; Entrée vide → ligne `! Numéro du téléphone : non réglé` ; `phone.number` déjà réglé, `--json` ou hors terminal → aucune question, rien d'enregistré (spec US1 scénarios 1–7, data-model.md `setupRun.numberSkipped`)

### Implementation

- [X] T005 [US1] Réécrire `askNumber` dans `setup.go` selon research.md R1 : proposition `[O/n]` du numéro du téléphone validé par `normalizeContactNumber(n, country)` (data-model.md `setupRun.id.number`), sinon `askValid` « Numéro de ce téléphone (Entrée pour passer) : », `numberSkipped` sur Entrée vide ; numéro affiché via `a.show()` (masqué avec `--mask`)
- [X] T006 [US1] Ajouter `numberMissing` au `setupReport` (non exporté en JSON) rempli par `report` quand `numberSkipped`, et la ligne `! Numéro du téléphone : non réglé : bsms config set phone.number <numéro>` dans `writeSetup` (contracts/cli.md) sans changer `Complete` ni le code de sortie (FR-005)

**Checkpoint** : US1 utilisable seule ; `bsms about` montre le numéro après un setup.

---

## Phase 4 : User Story 2 – Un SMS de test vérifie l'envoi et la réception (P2)

**Goal** : après un setup complet, un SMS de test est proposé, envoyé au téléphone lui-même, puis retrouvé parmi les messages reçus.

**Independent Test** : faux téléphone : Entrée → `Send` appelé une fois avec le numéro et « Test appairage bsms » ; le faux `Inbox` rend le SMS → `✓ Réception du SMS de test`.

### Tests (écrits d'abord)

- [X] T007 [US2] `TestSetupTestSMS` dans `setup_test.go` : question affichant le numéro ; Entrée → un seul `Send` (numéro fictif, texte fixe) puis `✓ SMS de test accepté par le téléphone` et `✓ Réception du SMS de test` ; « n » → aucun `Send`, suggestion `bsms send …` conservée ; `errRefused` → avertissement sans attente ; `errUnknown` → avertissement, un seul `Send` ; SMS absent → `! Réception du SMS de test : non retrouvé` après le délai (délai raccourci dans le test) ; `--json`, hors terminal, setup incomplet, numéro vide → aucun `Send` ; réception désactivée → vérifiée, `inbox.enabled` inchangé, aucune ligne `received` en base (spec US2 scénarios 1–7, FR-011, FR-013)
- [X] T008 [P] [US2] `TestFindTestSMS` dans `setup_test.go` : reconnaissance par émetteur normalisé, heure ≥ envoi − 2 min et texte exact ; ignore un autre émetteur, un texte différent, un SMS plus ancien, une entrée non SMS ; `Message` appelé avec `wasUnread` pour remettre non lu (data-model.md « SMS de test », research.md R3)

### Implementation

- [X] T009 [US2] `findTestSMS(ctx, number, sentAt)` dans `setup.go` : `openSession`, `Inbox(sentAt−2 min, 0, 100)`, filtre, `Message(handle, !e.Read)`, comparaison ; aucune écriture en base (research.md R3)
- [X] T010 [US2] `testSMS(ctx)` dans `setup.go` : conditions de FR-007/FR-011, `confirm` « Envoyer un SMS de test à <numéro> ? [O/n] », envoi par `openSession` + `Send` dans `--timeout`, résultats et avertissements de contracts/cli.md, puis attente par `findTestSMS` toutes les `testSMSEvery` (5 s) pendant `testSMSWait` (60 s), verrou libéré entre deux consultations, Ctrl+C respecté (research.md R2, R4, data-model.md « SMS de test »)
- [X] T011 [US2] Brancher `testSMS` dans `RunE` de `newSetupCmd` entre `writeSetup` et `writeSetupNext` ; omettre `bsms send …` des suggestions seulement si le test a été accepté par le téléphone (FR-012)

**Checkpoint** : US1 + US2 : parcours complet sans copier-coller.

---

## Phase 5 : User Story 3 – Setup montre qu'il travaille (P3)

**Goal** : l'indicateur animé de bsms accompagne chaque étape d'attente.

**Independent Test** : `isTTY` vrai → la sortie d'erreur contient les trames de l'indicateur et les efface ; `isTTY` faux ou `--json` → aucune séquence `\r` ni `\x1b[`.

### Tests (écrits d'abord)

- [X] T012 [P] [US3] `live_test.go` : `statusText` de `phaseStep` rend « <libellé>  <durée> » (data-model.md « Étape animée »)
- [X] T013 [US3] `TestSetupAnimation` dans `setup_test.go` : terminal simulé → trames et effacement autour des étapes (vérification, test d'accès, lecture du réseau, envoi et attente du SMS de test) ; aucune animation active pendant une question (la question est écrite hors ligne animée) ; hors terminal, `--json`, `TERM=dumb` → aucune séquence de contrôle (FR-015, FR-016, SC-005)

### Implementation

- [X] T014 [P] [US3] `live.go` : phase `phaseStep` et champ `Label` dans `liveStatus`, rendu dans `statusText` (research.md R5)
- [X] T015 [US3] `setupRun.busy(label, fn)` dans `setup.go` (research.md R5) et son usage autour de `state`, connexion, allumage, `testAccess`, `readNetwork`, `waitConnected`, envoi et attente du SMS de test ; libellés de contracts/cli.md ; les sorties `--verbose` passent par l'indicateur

**Checkpoint** : les trois histoires fonctionnent.

---

## Phase 6 : Polish

- [X] T016 [P] Aide de `bsms setup` (`Long` dans `setup.go`) : numéro proposé/enregistré, SMS de test `[O/n]` (accepté par le téléphone, réception vérifiée 60 s, rien d'enregistré), animations ; retirer « n'envoie aucun SMS » (FR-017)
- [X] T017 [P] README.md, section setup : numéro guidé, SMS de test, animations, exemple de sortie de contracts/cli.md (numéros fictifs) (FR-017)
- [X] T018 `gofmt`, `task lint`, `go test -p 1 -count=1 .` verts
- [ ] T019 Validation manuelle quickstart.md (par l'utilisateur : envoi réel accepté par lui seul, constitution IV)

---

## Dependencies & Execution Order

- Phase 1 → Phase 2 → US1 → US2 (le test a besoin du numéro) ; US3 ne dépend que de Phase 2 mais
  T015 enveloppe aussi l'envoi et l'attente de US2, donc après T010.
- Tous les changements de code sont dans `setup.go` : tâches séquentielles, sauf `live.go` (T012,
  T014), T008 et la documentation (T016, T017).

## Parallel Example

```text
T012 (live_test.go) et T014 (live.go) pendant T009–T011 (setup.go)
T016 (aide) et T017 (README) ensemble
```

## Implementation Strategy

MVP = US1 (corrige le numéro jamais enregistré). Puis US2 (parcours complet), puis US3 (confort).
Une seule PR, livrée en une release mineure.
