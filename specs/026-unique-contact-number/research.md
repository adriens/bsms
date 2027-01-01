# Research: Un numéro, un seul contact (026)

## R1 — Où poser l'unicité

- **Decision**: migration 8. Elle remplace l'index simple `contact_number` par `CREATE UNIQUE INDEX contact_number ON contact (number)` et ajoute `CREATE UNIQUE INDEX contact_email ON contact (lower(email)) WHERE email IS NOT NULL`. L'alias est déjà unique (`key TEXT NOT NULL UNIQUE`).
- **Rationale**: la base refuse elle-même les doublons, y compris lors d'écritures simultanées ou par un chemin oublié (FR-001). Le numéro est déjà normalisé à l'écriture (`normalizeContactNumber`), donc comparer la valeur enregistrée suffit. Le domaine de l'e-mail est déjà mis en minuscules (`normEmail`) ; `lower()` étend l'insensibilité à la casse à la partie locale.
- **Alternatives considered**: déclencheurs SQL qui tolèrent les doublons anciens (option B de la clarification, écartée) ; contrainte seulement dans le code (ancienne spec, écartée).
- **Note**: le `lower()` de SQLite ne traite que l'ASCII. Une adresse avec des lettres accentuées dans la partie locale reste sensible à la casse pour ces lettres. C'est rare et sans risque ; les contrôles Go utilisent la même expression SQL pour rester alignés.

## R2 — Fusion pendant la migration

- **Decision**: `migrate` accepte une étape Go avant le SQL d'une migration : `migrationSteps = map[int]func(tx *sql.Tx, r *upgradeReport) error{8: mergeDuplicates}`. Elle s'exécute dans la même transaction que le SQL, donc une erreur annule tout (FR-008).
- **Rationale**: la fusion demande de la logique (ordre d'ancienneté, champs, groupes, refus de SMS) difficile à écrire en SQL pur. La transaction unique garantit « tout ou rien ».
- **Alternatives considered**: tout en SQL (illisible, difficile à tester) ; fusion dans une commande séparée (la base ne s'ouvrirait plus tant que la contrainte échoue).

## R3 — Règles de fusion

- **Decision**:
  1. Pour chaque `number` présent plusieurs fois, lire les contacts `ORDER BY created_at, id`. Le premier est gardé.
  2. Pour chaque autre contact, dans cet ordre :
     - `INSERT OR IGNORE INTO group_member` le gardé dans chacun de ses groupes ;
     - pour chaque champ texte facultatif (`contactTextColumns`) : vide chez le gardé → repris ; rempli des deux côtés et différent → valeur abandonnée ;
     - refus de SMS : si l'un a refusé, le gardé refuse, date = la plus ancienne ;
     - suppression du contact (`group_member` suit par `ON DELETE CASCADE`).
  3. Mise à jour du gardé en une seule fois, après les suppressions, pour ne pas heurter l'index unique de `client_id`.
  4. Puis, pour chaque `lower(email)` présent plusieurs fois : le plus ancien le garde, `email = NULL` pour les autres, chaque adresse retirée est notée.
- **Rationale**: l'ordre d'ancienneté est déterministe et reproductible ; rien n'est perdu sans être listé (SC-003).
- **Alternatives considered**: garder le contact le plus récent ou le plus complet (moins prévisible).

## R4 — Copie de la base avant fusion

- **Decision**: avant la transaction de migration, si `schema_version < 8` et qu'au moins un numéro ou un e-mail est en double, `VACUUM INTO '<db>.avant-fusion-<AAAAMMJJ-HHMMSS>'`, puis `chmod 0600`. La copie est faite hors transaction, car `VACUUM INTO` n'y est pas permis. Si la transaction trouve des doublons alors qu'aucune copie n'a été faite (écriture concurrente entre-temps), la migration échoue sans rien changer, et la prochaine ouverture refait la copie.
- **Rationale**: la constitution exige des migrations « sans perte de données ». La copie rend tout récupérable (FR-006). Sans doublon, pas de copie, rien de visible (US2 scénario 5).
- **Alternatives considered**: copie systématique à chaque migration (encombrant, hors sujet) ; copie des seuls contacts supprimés dans une table (les valeurs abandonnées seraient éparpillées).

## R5 — Compte rendu et principe II

- **Decision**: la migration remplit un `upgradeReport` (gardés, supprimés, valeurs abandonnées, e-mails retirés, chemin de la copie). `openStore` le garde dans `st.upgrade`. S'il n'est pas vide :
  - le détail est écrit dans `<copie>.txt` (mode 0600), avec les alias et les valeurs ;
  - `withStore`/`withExistingStore` (cli.go) affichent une fois sur la sortie d'erreur les nombres et les deux chemins ;
  - le détail n'y est affiché que si la sortie d'erreur est un terminal (`isTerminal`) ; `--mask` masque alors les numéros ;
  - un événement `contacts_merged` (niveau warn, symbole ⇉, `count` = contacts supprimés) est inséré dans la même transaction, sans nom ni numéro.
- **Rationale**: le principe II interdit les contacts dans les journaux. `bsms serve` écrit sa sortie d'erreur dans ses logs : hors terminal, on ne montre que des nombres. Le fichier privé garde le détail.
- **Alternatives considered**: détail toujours sur la sortie d'erreur (viole II sous serve) ; détail seulement dans le journal (viole II).

## R6 — Refus lisibles à l'ajout et à la modification

- **Decision**: `checkNumberFree(q, number, self)` et `checkEmailFree(q, email, self)`, sur le modèle de `checkClientIDFree`, appelés dans `addContact` et `updateContact`. Ils renvoient un `usagef` (code 2) : « numéro déjà utilisé par maman : bsms contact edit maman … ou bsms contact rm maman ». Filet de sécurité : `uniqueViolation(err)` traduit une erreur `UNIQUE constraint failed: index 'contact_number'` / `'contact_email'` venue de la base dans le même message, avec le contact lu à nouveau.
- **Rationale**: le message nomme le propriétaire (FR-002) ; la base reste l'arbitre (US1 scénario 8).
- **JSON**: type d'erreur `takenError` (code 2), rendu par `output.go` comme `setupError` ou `deleteError` : `{"error", "code": 2, "field": "number"|"email", "owner": "maman"}`.

## R7 — Import vCard

- **Decision**: `planImport` suit déjà les numéros (`numberOwner`). Ajouter `emailOwner` (clé `strings.ToLower`), alimenté par la base puis par le fichier. Une fiche dont l'e-mail appartient à un autre alias est ignorée (« e-mail déjà présent : <alias> »).
- **Rationale**: même comportement que pour le numéro ; l'import reste atomique.
- **Note**: `strings.ToLower` traite l'Unicode alors que SQL `lower()` ne traite que l'ASCII. Le seul écart possible est un refus en trop à l'import, jamais un doublon qui passe.

## R8 — Fin de l'expéditeur ambigu

- **Decision**:
  - `resolveSender` lit au plus un contact ;
  - `sender.Ambiguous`, l'étiquette « (ambigu) » et le refus de STOP ambigu (inbox.go:491) disparaissent ;
  - `tui_inbox.go` est simplifié.
  - Le champ JSON `from.ambiguous` (CLI `--json` et API `/inbox`) reste présent, toujours `[]`, marqué obsolète dans `openapi.json`, pour ne pas casser les scripts.
- **Rationale**: FR-010 ; stabilité de l'API (principe V).
- **Alternatives considered**: supprimer le champ (rupture pour les consommateurs de l'API).

## R9 — Impact sur 025

- **Decision**: 026 prend la migration 8. 025, rebasée, passe à la migration 9 et retire son refus « expéditeur ambigu » (FR-007 de 025).
