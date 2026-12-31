---

description: "Task list for feature 003-address-book"
---

# Tasks: Carnet d'adresses et envoi par alias

**Input**: Design documents from `specs/003-address-book/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/, quickstart.md

**Tests**: inclus — constitution IV et FR-013 : logique testable sans Bluetooth, base
`t.TempDir()`, faux téléphone de cli_test.go, noms et numéros fictifs `+687000xxx` uniquement.

## Format: `[ID] [P?] [Story] Description`

- **[P]** : parallélisable (fichiers différents, pas de dépendance sur une tâche inachevée)
- **[Story]** : user story de spec.md (US1…US5)

**Ordre** : US2 (gérer le carnet) passe avant US1 (envoyer à un alias) : même priorité P1, et
US2 est le préalable déclaré de US1.

---

## Phase 1: Setup

- [X] T001 Vérifier la base de départ : `gofmt -l .`, `go vet ./...`, `go test ./...` verts sur la branche `003-address-book` ; aucune dépendance à ajouter (plan.md Technical Context)

---

## Phase 2: Foundational (Blocking Prerequisites)

**⚠️ CRITICAL** : aucune user story ne peut commencer avant la fin de cette phase.

- [X] T002 Dans store.go, ajouter la migration 2 à la fin de `migrations` (migration 1 intacte) : tables `contact` (data-model.md contact.id, contact.alias, contact.key, contact.name, contact.number, contact.note, contact.created_at, contact.updated_at ; index sur `number`), `contact_group` (data-model.md contact_group.id, contact_group.name, contact_group.key, contact_group.description, contact_group.created_at, contact_group.updated_at), `group_member` (data-model.md group_member.group_id, group_member.contact_id ; PK du couple, index `contact_id`), `setting` (data-model.md setting.name, setting.value), triggers `contact_key_free` / `group_key_free` (INSERT et UPDATE OF key, data-model.md « Triggers d'espace de noms »), `ALTER TABLE sms ADD COLUMN alias TEXT`, `ADD COLUMN group_name TEXT` (data-model.md sms.alias, sms.group_name) ; vérifier que `foreign_keys=ON` est bien actif sur la connexion (research.md R1, R11 ; FR-011)
- [X] T003 Dans store.go, champs `Alias *string` / `Group *string` (tags JSON `alias`, `group`) sur `queuedSMS`, lus par `scanSMS` et toutes les requêtes SELECT ; `enqueue` reçoit alias et groupe (nil pour un numéro littéral) ; `replay` recopie `alias` et `group_name` (data-model.md sms.alias, sms.group_name ; FR-007, FR-009 ; contracts/json-output.md « Objet SMS »)
- [X] T004 [P] Dans store_test.go : base v0.2.0 simulée (migration 1 seule + SMS en file et en historique) puis ouverture → migration 2 appliquée, SMS intacts avec `alias`/`group` nuls (SC-005) ; double ouverture idempotente ; trigger : insérer un groupe dont la clé existe en contact (et l'inverse, y compris par UPDATE) → erreur ; `UNIQUE(key)` refuse `Michele` après `michele` ; suppression d'un contact → lignes `group_member` supprimées
- [X] T005 [P] Créer contacts.go — règles pures : `aliasRe` `^\p{L}[\p{L}\p{N}._-]{0,31}$` et `validAlias` (data-model.md contact.alias, contact_group.name ; message rappelant la règle), `aliasKey` = `strings.ToLower` (data-model.md contact.key, contact_group.key), `isNumberLike(s)` (premier caractère `+`, chiffre ou `(` ; research.md R2), `validCountry` (data-model.md setting.value), `normalizeContactNumber(raw, country) (number string, warning string, err error)` selon research.md R3 (`normalizeNumber` puis `+` / `00` / un `0` retiré / avertissement si pas d'indicatif) (data-model.md contact.number), validations de longueur de data-model.md contact.name, contact.note, contact_group.description (sans saut de ligne pour `name`)
- [X] T006 [P] Créer contacts_test.go (tests table) : alias valides (`michele`, `Élodie`, `jean-paul.2`) et refusés (`0612`, `+33…`, `--queue`, `-`, 33 caractères, vide) ; `aliasKey("Élodie") == "élodie"` ; normalisation : `0639980001`+`+33` → `+33639980001`, `000001` (préfixe `00` suivi de `0`) → erreur, `0612345678`+`+33` → `+33612345678`, `0033612…` → `+33612…`, `+687…` inchangé, local sans indicatif → inchangé + avertissement, invalide → erreur ; `validCountry` (`+687`, `+1` OK ; `687`, `+0`, `+1234` refusés)
- [X] T007 Dans contacts.go, accès réglages : `getSetting`, `setSetting`, `unsetSetting`, `allSettings` sur `store` ; liste des réglages connus `{"country"}` avec validateur (data-model.md setting.name, setting.value ; FR-021)

**Checkpoint** : schéma migré, règles d'alias et de numéro testées.

---

## Phase 3: User Story 2 - Gérer le carnet (Priority: P1) 🎯 MVP (1/2)

**Goal** : ajouter, lister, rechercher, afficher, modifier, supprimer un contact ; configurer l'indicatif.

**Independent Test** : ajouter deux contacts, lister, renommer l'un, changer le numéro de l'autre, en supprimer un, relister — sans Bluetooth.

- [X] T008 [P] [US2] Dans contacts_cli_test.go (nouveau, via `runCLI`) : `config set country +33` puis `contact add lucie 0639980001` → `+33639980001`, `contact add michele +687000001 --name Michèle` ; doublon de casse → 2 ; alias/numéro invalides → 2 avec règle ; sans indicatif → avertissement stderr ; `contact list` trié + fragment (alias, nom, numéro) + `aucun contact` ; `show` / `edit` (`--alias`, `--number`, `--name ""`, aucune option → 2) ; `rm` → les SMS en file gardent leur numéro (FR-009) ; alias inconnu → 2 avec suggestions ; `--json` conforme à contracts/json-output.md ; `config get|unset`, nom inconnu → 2
- [X] T009 [US2] Dans contacts.go, type `contact` (tags JSON de contracts/json-output.md « Objets ») et requêtes : `addContact`, `getContact(alias)` par `key`, `listContacts(fragment)` (sous-chaîne casse ignorée sur alias, nom, numéro ; tri par `key` ; groupes de chaque contact), `updateContact` (renomme `alias`+`key`, met `updated_at`), `removeContact` (renvoie les groupes quittés) ; conversion des erreurs `UNIQUE` / trigger en `usageError` « alias déjà utilisé : x (contact|groupe) » (data-model.md contact.alias, contact.key, contact.number, contact.name, contact.note, contact.updated_at ; FR-002, FR-008, FR-009)
- [X] T010 [US2] Dans contacts.go, `suggest(key string, keys []string) []string` : préfixe commun, sous-chaîne, puis Levenshtein ≤ 2, au plus 3, sans doublon, ordre stable ; `notFoundError(name)` → `usageError` avec suggestions et `ajoute-le : bsms contact add <nom> <numéro>` ; champ `suggestions` dans le JSON d'erreur (output.go si besoin) (research.md R6 ; FR-005 ; contracts/json-output.md « Erreurs »)
- [X] T011 [US2] Créer contacts_cli.go : `newContactCmd` avec `add` (args `<alias> <numéro>`, `--name`, `--note` ; `--group` répétable ajouté en US4), `list [fragment]`, `show`, `edit` (`--alias`, `--number`, `--name`, `--note` détectés par `Flags().Changed`), `rm` ; rendus humains (tableau `ALIAS NOM NUMÉRO GROUPES`, messages de contracts/cli.md « contact ») et JSON ; avertissement d'indicatif sur stderr (supprimé en `--json`, mis dans `warnings`) ; ajout et modification passent par `normalizeContactNumber` avec `country` lu en base (`edit` ne reconvertit le numéro que si `--number` est fourni) (contracts/cli.md ; FR-008, FR-021)
- [X] T012 [US2] Dans contacts_cli.go, `newConfigCmd` : `get [nom]`, `set <nom> <valeur>`, `unset <nom>` (contracts/cli.md « config »), puis enregistrer `contact` et `config` dans `newRootCmd` (cli.go) avec `withStore`

**Checkpoint** : carnet gérable de bout en bout en CLI.

---

## Phase 4: User Story 1 - Envoyer un SMS à un alias (Priority: P1) 🎯 MVP (2/2)

**Goal** : `send <alias>` en immédiat, `--queue` et `--dry-run`, numéro et nom affichés.

**Independent Test** : contact `michele` fictif, `send michele "…"` contre le faux téléphone → envoyé au bon numéro, sortie avec nom et numéro ; `send inconnu` → rien envoyé.

- [X] T013 [P] [US1] Dans cli_test.go : `send michele` → faux téléphone reçoit `+687000001`, sortie `… pour Michèle (+687000001)` ; `Michele` (casse) idem ; `--queue` → SMS avec `alias` figé, puis `contact edit --number` → SMS en file inchangé ; `send michel` → 2, suggestion `michele`, aucun `Send` ni SMS en file ; `send +687000001` → comportement 001 et **aucune base ouverte** (fabrique de store qui échoue) ; base illisible + alias → erreur claire ; `--json` avec `alias`, `name`, `number` (contracts/json-output.md « send (alias de contact) »)
- [X] T014 [US1] Dans contacts.go, `recipient{Alias, Name, Number string}` et `resolve(st, name) (recipients []recipient, group string, err error)` : contact par `key` ; groupe (implémenté en US4, renvoie ici `notFoundError` s'il n'y a pas de contact) (research.md R6 ; data-model.md « Résolution d'un destinataire »)
- [X] T015 [US1] Dans cli.go `newSendCmd` : si `isNumberLike(arg)` → chemin 001/002 inchangé ; sinon `withStore` + `resolve`, puis envoi immédiat, `--dry-run` ou `enqueue(…, alias, nil)` vers le numéro résolu ; libellé destinataire `Nom (+num)` (alias si pas de nom) dans les messages de succès, d'échec et de dry-run ; `alias`/`name` dans le JSON ; l'étape `--verbose` « envoi à <numéro> » devient « envoi (<encodage>, N SMS) », sans numéro ni alias, et cli_test.go vérifie que `--verbose` ne contient pas le numéro (research.md R10 ; constitution II) (FR-004, FR-006, FR-007, FR-010 ; contracts/cli.md « send »)
- [X] T016 [US1] Dans queue_cli.go : destinataire affiché `alias (numéro)` (ou `groupe/alias (numéro)`) dans `queue list|history|dlq` quand `alias` est renseigné ; événements de `queue poll --watch` inchangés (identifiants seulement) + test dans queue_cli_test.go que les journaux `--watch` ne contiennent ni alias ni numéro (research.md R10 ; FR-010, SC-006)

**Checkpoint** : MVP — carnet + envoi par alias livrables.

---

## Phase 5: User Story 3 - Import vCard (Priority: P2)

**Goal** : `contact import <fichier.vcf|->` avec résumé, `--dry-run`, `--replace`.

**Independent Test** : fichier fictif de 4 fiches (valide, sans numéro, alias existant, deux numéros) → 2 ajoutés, 2 signalés, rien écrasé.

- [X] T017 [P] [US3] Créer testdata/contacts-21.vcf (Android 2.1 : `ENCODING=QUOTED-PRINTABLE;CHARSET=UTF-8`, ligne douce `=`, `TEL;CELL:`, `TEL;HOME:`), testdata/contacts-30.vcf (repli de ligne, `TYPE=cell`, `NICKNAME`, échappements `\,`), testdata/contacts-40.vcf (`TYPE="cell,voice"`, `VALUE=uri:tel:+687…`), testdata/not-vcard.txt — noms et numéros fictifs `+687000xxx` uniquement (FR-013)
- [X] T018 [P] [US3] Créer vcard_test.go : parsing des 3 fichiers (nom accentué décodé du QP, repli, échappements, types) ; choix du numéro mobile sinon premier, note « 2 numéros » ; dérivation d'alias (`NICKNAME` valide prioritaire, `Jean Dupont` → `jean-dupont`, nom commençant par un chiffre ou vide → fiche ignorée avec cause) ; plan d'import : alias existant → `skipped`, `--replace` → `replaced`, collision avec un groupe → toujours `skipped`, doublon dans le même fichier → `skipped`, numéro déjà porté par un autre contact → `skipped` « numéro déjà présent : paul », nom > 100 caractères → tronqué avec note, sans numéro valide → `skipped` ; fichier non vCard → erreur
- [X] T019 [US3] Créer vcard.go : `parseVCards(r io.Reader) ([]vcard, error)` (dépliage des lignes, groupes de propriété `item1.TEL`, paramètres nus et `TYPE=` listés/quotés, `mime/quotedprintable` + charset UTF-8, échappements, `tel:`) ; propriétés `NICKNAME`, `FN`, `N`, `TEL` ; aucune fiche → erreur « fichier vCard sans fiche » (research.md R4)
- [X] T020 [US3] Dans vcard.go, `deriveAlias(card)` et `planImport(st, cards, country, replace) []importEntry` (action, cause, note ; numéros via `normalizeContactNumber`, doublons de numéro détectés sur le numéro normalisé ; nom tronqué à 100 caractères) puis `applyImport(st, plan)` en **une transaction** (research.md R4, R5 ; data-model.md contact.alias, contact.number, contact.name ; FR-012)
- [X] T021 [US3] Dans contacts_cli.go, `contact import <fichier|->` (`-` = stdin), `--dry-run`, `--replace` ; lignes `+ / = / !` et bilan de contracts/cli.md, JSON de contracts/json-output.md « contact import » ; fichier illisible → 2 ; tests CLI dans contacts_cli_test.go (import, réimport tout ignoré, `--dry-run` n'écrit rien)

---

## Phase 6: User Story 4 - Envoyer à un groupe (Priority: P2)

**Goal** : groupes gérés en CLI ; `send <groupe>` avec confirmation, `--force`, session unique.

**Independent Test** : groupe de 3 contacts, `send --queue --force famille "…"` → 3 SMS même priorité/échéance, sortie listant les destinataires.

- [X] T022 [P] [US4] Dans contacts_cli_test.go : `group create famille michele paul`, `add` (déjà membre → mention, inconnu → 2 et rien ajouté), `remove`, `rename`, `rm` (contacts conservés), `show`, `list` ; nom déjà pris par un contact → 2 ; `contact add --group famille` et groupe inconnu → 2 ; `contact rm` retire du groupe ; JSON conforme
- [X] T023 [P] [US4] Dans cli_test.go : `send --queue --force famille` → N SMS (numéros distincts, doublon de numéro dédoublonné, `group_name` figé) ; groupe vide → 2 ; hors terminal sans `--force` → 2, rien en file ; terminal simulé + réponse `n` / vide → 1 « envoi annulé », `o` → envoyé ; `--dry-run` sans question ; immédiat : une seule session ouverte, rejet au 2e → on continue, code 1 ; inconnu au 2e → 3e `non envoyé`, arrêt, code 3 ; JSON `results` (contracts/json-output.md « send (groupe, immédiat) »)
- [X] T024 [US4] Dans contacts.go, type `group` et requêtes : `createGroup(name, desc, members)` (transaction), `getGroup` avec membres triés, `listGroups` (taille), `addMembers` / `removeMembers` (alias inconnu → `notFoundError`, rien modifié), `renameGroup`, `removeGroup` ; `resolve` gère les groupes : membres triés par alias, dédoublonnés par numéro (premier alias gardé), groupe vide → `usageError` (data-model.md contact_group.name, contact_group.key, contact_group.description, group_member.group_id, group_member.contact_id ; FR-014, FR-015)
- [X] T025 [US4] Dans contacts_cli.go, `newGroupCmd` (`create [nom [alias…]] [--description]`, `list`, `show`, `add`, `remove`, `rename`, `rm`) et `--group` répétable de `contact add` (transaction avec l'ajout) ; enregistrement dans `newRootCmd` (contracts/cli.md « group »)
- [X] T026 [US4] Créer wizard.go : `prompter{in *bufio.Reader, out io.Writer}` avec `ask(ctx, question) (string, error)` (lecture dans une goroutine, `ctx.Done()` et EOF → `errAborted`) ; `confirmGroupSend(ctx, p, group, recipients) (bool, error)` : liste sur stderr puis `[o/N]`, seuls `o`/`oui` acceptent (research.md R7, R9 ; FR-020)
- [X] T027 [US4] Dans cli.go `newSendCmd` : `--force` ; pour un groupe : `--dry-run` → liste ; sinon confirmation si stdin et stderr sont des terminaux (détection injectable comme `isTerminal`), sinon sans `--force` → `usageError` ; texte lu sur stdin + groupe sans `--force` → 2 ; `--queue` → N `enqueue` en **une transaction** (alias et groupe figés) ; immédiat → un `pick`, une `openSession` (verrou compris), boucle `Send` : `errRefused` → rejeté et continue, autre erreur → inconnu, arrêt, restants `not_sent` ; rendu ligne par ligne + bilan, code le pire (3 > 1 > 0) ; JSON `results` ; étapes `--verbose` par rang (« destinataire 2/3 »), jamais d'alias ni de numéro (research.md R7, R10 ; FR-015, FR-016, FR-020 ; contracts/cli.md « send »)

---

## Phase 7: User Story 5 - Aide à la saisie (Priority: P3)

**Goal** : complétion Tab des alias/groupes, assistants interactifs, exemples d'aide.

**Independent Test** : `__complete send mi` sur un carnet fictif → `michele` ; assistant avec réponses simulées → contact créé avec les mêmes validations.

- [X] T028 [P] [US5] Créer wizard_test.go et compléter contacts_cli_test.go : réponses simulées (alias invalide redemandé avec la règle, numéro local converti affiché, groupe inconnu redemandé, `?mi` liste les contacts), récapitulatif + `O` → enregistré, `n` → rien ; EOF au milieu → `abandon, rien n'est enregistré`, code 1, base vide ; assistant de groupe dont un membre choisi est supprimé avant la confirmation → refus explicite citant le membre disparu, rien enregistré ; hors terminal → 2 avec la forme non interactive ; `bsms __complete send mi` → `michele\tMichèle` + directive NoFileComp ; base illisible → aucune ligne de proposition, pas d'erreur sur stderr
- [X] T029 [US5] Dans wizard.go, `contactWizard(ctx, p, st)` (alias, numéro avec conversion affichée, nom, note, groupes existants, récapitulatif `[O/n]`) et `groupWizard(ctx, p, st)` (nom, description, membres avec recherche `?texte`, récapitulatif) ; chaque réponse validée par les mêmes fonctions que la CLI ; écriture en une transaction à la fin (research.md R9 ; FR-018)
- [X] T030 [US5] Dans contacts_cli.go, `contact add` et `group create` sans argument : assistant si stdin est un terminal, sinon `usageError` avec la commande équivalente (contracts/cli.md « Assistant interactif »)
- [X] T031 [US5] Dans contacts_cli.go et cli.go, `ValidArgsFunction` : `send` (1er arg : alias + groupes), `contact show|edit|rm`, `group …` (1er arg : groupes ; suivants pour `add`/`remove` : alias), `config` (`country`) ; préfixe insensible à la casse, `alias\tnom`, `ShellCompDirectiveNoFileComp`, toute erreur → liste vide silencieuse (research.md R8 ; FR-017, SC-009)
- [X] T032 [US5] Champ `Example` (données fictives `michele`, `+687000001`, `famille`) sur `send`, `contact` et ses sous-commandes, `group` et ses sous-commandes, `config` (FR-019)

---

## Phase 8: Polish & Cross-Cutting

- [ ] T033 [P] README.md : sections carnet, groupes (confirmation, `--force`), import vCard (export Android), indicatif `config set country`, complétion `bsms completion …`, assistant ; exemples fictifs
- [X] T034 [P] Test de performance léger dans contacts_test.go : 1 000 contacts → `listContacts("mi")`, `suggest` et complétion < 500 ms (SC-004, SC-009)
- [ ] T035 Lancer `gofmt -l .`, `go vet ./...`, `go test ./...`, `CGO_ENABLED=0 go build` puis dérouler quickstart.md (§2 à §8) avec une `BSMS_DB` jetable
- [ ] T036 Revue de code (agent code-review) des changements de la branche, correction des problèmes trouvés, puis marquer les tâches `[X]`

---

## Dependencies & Execution Order

- **Setup (T001)** → **Foundational (T002–T007)** → user stories.
- **US2 (T008–T012)** → **US1 (T013–T016)** : US1 a besoin de contacts.
- **US3 (T017–T021)** : dépend de US2 seulement ; parallélisable avec US1 et US4.
- **US4 (T022–T027)** : dépend de US1 (`resolve`, `send`) ; T026 est requis par T027.
- **US5 (T028–T032)** : dépend de US2 et US4 (assistant de groupe, `prompter` de T026).
- **Polish (T033–T036)** : après toutes les stories retenues.

Dans chaque story : tests d'abord (ils échouent), puis implémentation. Fichiers partagés
(contacts.go, contacts_cli.go, cli.go) → tâches séquentielles.

## Parallel Examples

- Foundational : T004 (store_test.go), T005 (contacts.go) et T006 (contacts_test.go) après T002–T003.
- US3 : T017 (testdata) ∥ T018 (vcard_test.go) ; vcard.go (T019–T020) indépendant de cli.go, donc
  parallélisable avec US1/US4 si plusieurs personnes.
- US4 : T022 ∥ T023 (fichiers de test différents).
- Polish : T033 ∥ T034.

## Implementation Strategy

1. **MVP** = Phases 1–4 (carnet + `send <alias>`) : livrable seul, valider avec quickstart §2–§3.
2. **+US3** import vCard → **+US4** groupes → **+US5** aide à la saisie, chacun validé par sa
   section du quickstart.
3. Une PR pour toute la 003, release **v0.3.0** (ne jamais supprimer de tag ni de release).
